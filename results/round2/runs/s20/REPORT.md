# Audit: scheduler and port parsing (TLA+/TLC)

No Go code was run. "Confirmed" means: the defect is visible in the source, and TLC found a counterexample in a
hand-written model of that source. It does not mean it was reproduced in the binary. For each finding, a model variant
with only the suggested repair passes the same invariant (`*_fix`), so the counterexample is not a modelling artefact
of the other parts. No production files were changed.

## Summary

| # | Defect | Location | Requirement |
|---|---|---|---|
| 1 | Success does not reset the failure count | `internal/probe.go:45-49` | consecutive failures |
| 2 | Only the last dependency decides whether a task is blocked | `internal/run.go:348-355` | dependencies |
| 3 | A service that stalls while starting counts as ready | `internal/verified/phase/phase.go:10-11` | dependencies |
| 4 | Service with a readiness probe but no ports is "running" at once | `internal/run.go:488-494` | dependencies |
| 5 | `restartPolicy: OnFailure` never restarts | `internal/run.go:560-565` | restart |
| 6 | A task failed by a probe is never restarted, and its failure is erased | `internal/run.go:466-486, 545-549` | restart |
| 7 | Log-file creation failure bypasses the restart policy | `internal/run.go:510-514` | restart |
| 8 | Port string is written host:container, read container:host | `internal/types/port.go:42-59, 66` | port round trip |
| 9 | Newest, not oldest, output is compared with the sources | `internal/types/task.go:189-201` | up to date |
| 10 | Edits inside a watched source directory are not seen by `Skip` | `internal/types/task.go:179-187` | up to date |
| 11 | Integer ports are silently truncated to 16 bits | `internal/types/ports.go:31-34` | additional (port parsing) |
| 12 | A child can be started twice for one set of parent runs | `internal/run.go:425-426, 554-566` | additional (scheduler) |
| 13 | A run cancelled while waiting for a semaphore is "failed" and can abort the workflow | `internal/run.go:456-458` | additional (scheduler) |

## Confirmed findings

### 1. Failed health checks need not be in a row
- Expected: failure only after `failureThreshold` consecutive failures (also documented at `types/probe.go:23`).
- Observed: the success branch does `successes++` but never `failures = 0`; the total since start is compared.
- Input: `failureThreshold: 3`, probe results FAIL, ok, FAIL, FAIL. Declared failed after 2 in a row.
  With enough uptime, isolated failures eventually kill any healthy service.
- Evidence: `probe_code` violates `FailedOnlyAfterStreak` with that history (`fail=3, streak=2`);
  `probe_fix` passes for all histories up to 7 probes.
- Repair: set `failures = 0` on success.

### 2. Dependency check is overwritten by the last parent
- Expected: any incomplete parent blocks the task.
- Observed: the loop assigns `blocked = parent.blocked()` for every parent without `break` or OR.
- Schedule: `C.dependencies: [A, B]`. B succeeds while A is still pending or running; B queues C; the loop gets
  true for A and then false for B; C starts.
- Evidence: `blocked_code` violates `DepsReady` (A pending, B succeeded, C started); `blocked_fix` passes.
- Repair: `blocked = blocked || parent.blocked()`.

### 3. "stalled" hides that a service was never ready
- Expected: a service whose readiness probe has not succeeded blocks its children.
- Observed: `markStalled` (`task_node.go:53-63`) also turns "starting" into "stalled", and `phase.Blocked` treats a
  stalled service as up. The same assumption is in the completion check at `run.go:299-302`, so kit can also announce
  "all requested tasks are running".
- Schedule: `C.dependencies: [S, J]`, S is a service with a port. S prints nothing for 30 s (default stall timeout)
  and is not listening yet; then job J succeeds and queues C. C starts. The default readiness limit is
  20 probes x 5 s, longer than 30 s, so defaults allow this.
- Evidence: `stall_code` violates `DepsReady` with finding 2 already repaired; `stall_fix` passes.
- Repair: treat "stalled from starting" as blocked (separate phase or flag).

### 4. Readiness probe ignored when a service has no `ports`
- Expected: children wait for the configured readiness probe.
- Observed: `if t.Ports != nil {starting} else {running; queueChildren()}` never looks at `GetReadinessProbe()`.
- Input: `S: {command: ..., readinessProbe: "http://localhost:8080/ready"}` (no ports; the probe makes it a Service,
  `task.go:208`), `C.dependencies: [S]`. C is queued before S's process is even started. Needs no special timing.
- Evidence: `noports_code` violates `DepsReady` in 5 states; `noports_fix` passes.
- Repair: branch on `t.GetReadinessProbe() != nil`.

### 5. `OnFailure` restart policy is not implemented
- Expected: a failed task with `restartPolicy: OnFailure` (documented at `task.go:85`) is started again.
- Observed: only `"Always"` calls `restart()`; on error the goroutine then returns.
- Input: `J: {sh: "exit 1", restartPolicy: OnFailure}`. J runs once and stays "failed". Since the main loop exits only
  for policy `Never` (`run.go:288`), kit then waits forever.
- Evidence: `onfailure_code` violates `Restarted` (failed, nothing queued or running); `onfailure_fix` passes.
- Repair: also restart when `err != nil` and the policy is `OnFailure`.

### 6. Failure by liveness or readiness probe prevents the restart
- Expected: the task is restarted (`types/probe.go:11`, `task.go:47`: "it will be restarted if not"; services
  default to `Always`).
- Observed: the callbacks set "failed" and call `cancel()`. When the process ends, `ctx.Err()` is `Canceled`, so the
  code takes the "normal exit" branch: phase becomes "cancelled" and it returns before the hook and `restart()`.
- Schedule: service S, policy `Always`, probe reaches its failure limit, process is terminated. S stays "cancelled".
  By reading: the `onFailure` hook is also skipped, and the final exit no longer lists S as failed.
- Evidence: `probefail_code` violates `Restarted` (failed -> cancelled -> idle, empty queue); `probefail_fix` passes.
- Repair: record that a probe caused the cancellation and handle it as a failure.

### 7. Log-file error bypasses the restart policy
- Expected: with `restartPolicy: Always`, every failure leads to another start.
- Observed: when `os.Create(node.logFile)` fails, the task is set to "failed" and returns before the policy check.
- Input: service S with `log: missing-dir/s.log`; creating `missing-dir` afterwards does not help. S is never retried.
- Evidence: `logfile_code` violates `Restarted`; `logfile_fix` passes.
- Lower severity: the cause is often permanent. It is a defect under a literal reading of the requirement.

### 8. Port mapping is swapped by write and read
- Expected: container and host port are unchanged by a round trip.
- Observed: `String` emits `host:container` (line 66). `Unstring` reads `parts[0]` as container and `parts[1]` as host.
- Input: `{containerPort: 80, hostPort: 8080}` -> `"8080:80"` -> `{containerPort: 8080, hostPort: 80}`.
  `Ports.MarshalJSON`/`UnmarshalJSON` use the same two functions. If users write Docker-style `"8080:80"`, the
  container binding is also wrong.
- Evidence: `port_code` violates `RoundTrip` (TLC's instance: container 1, host 80); `port_fix` passes.
- Repair: parse `host:container`.
- Not counted: `{80, 0}` returns as `{80, 80}`. The effective host port is the same because 0 means "same as container".

### 9. One fresh output is enough to skip
- Expected: skip only if every output is newer than all sources.
- Observed: `latestTarget` is the maximum output time; only that is compared.
- Input: source mtime 2, `targets: [a, b]` with mtimes 1 and 3. Skipped although `a` is out of date.
- Evidence: `skip_code` violates `SkipSound` (source 1, targets 1 and 2); `skip_fix` passes.
- Repair: compare the oldest target.

### 10. Files inside a watched directory are not considered
- Expected: a changed source file makes the outputs out of date.
- Observed: `Skip` uses only `os.Stat(source).ModTime()`. For a directory this is the directory's own mtime, which an
  in-place edit of a contained file does not change. The watcher, by contrast, handles directories recursively
  (`run.go:127-142`).
- Input: `watch: src`, `targets: out`; build, then edit `src/main.c` in place. The watcher re-queues the task, and
  `Skip` reports it as up to date.
- Evidence: `skip_dir` violates `SkipSound` with finding 9 already repaired; `skip_fix` passes.
  The mtime behaviour is standard POSIX semantics and is an assumption of the model.
- Repair: walk source directories and take the newest mtime.

### 11. Integer ports wrap around (not one of the five requirements)
- Expected: an out-of-range port is rejected, as the string form is (`ParseUint(..., 16)`).
- Observed: `Port{ContainerPort: uint16(i)}` on an unchecked `int`.
- Input: `ports: 65616` becomes port 80; `ports: -1` becomes 65535.
- Evidence: `port_int` violates `IntFaithful` (n = -1); `port_fix` passes.

### 12. Duplicate start of a child (not one of the five requirements)
- Expected: one start per set of parent completions; this is the stated purpose of `dispatches.fresh` (`dispatch.go:12-15`).
- Observed: a parent becomes "succeeded" first and increments `gen` only later in `queueChildren`. The `onSuccess`
  hook (and the 3 s restart delay for `Always`) runs in between.
- Schedule: `C.dependencies: [A, B]`. B is "succeeded" and runs its hook; A's event for C arrives, C starts with
  B's old gen; B's hook ends, gen increases, B queues C; C looks fresh, so the running C is cancelled and started again.
- Evidence: `double_code` violates `RunOnce` (C started twice, A and B once each) with finding 2 repaired;
  `double_fix` (gen updated together with the phase) passes.

### 13. Superseded semaphore wait is reported as a failure (not one of the five requirements)
- Expected: cancelling a waiting run yields "cancelled", as at `run.go:546`.
- Observed: `sema.Acquire(ctx, 1)` returns the context error and the code sets "failed".
- Schedule: job J (default policy `Never`) waits for a semaphore; a file it watches changes, so its run is replaced;
  the old run sets "failed" and sends a poison pill; if the main loop reads the phase before the new run sets "waiting",
  it cancels the whole workflow (`run.go:288-291`). By reading, Ctrl-C during such a wait also reports "failed tasks".
- Evidence: `sema_code` violates `NoSpuriousAbort`; `sema_fix` passes.

## Hypotheses (from reading only, not model checked)

- `probeLoop` checks `ctx` only before a probe. A probe in flight when its run is replaced can still call the callback
  and write "running" or "failed" to the *new* run (`probe.go:22-56`, `run.go:467-484`). The window is narrow.
- After a short readiness failure, `successes` reaches the threshold again, so `queueChildren` runs again and restarts
  all children (`probe.go:52-53`, `run.go:477-479`). This may be intended.
- Dependencies are checked at dispatch, not when the command starts. A child waiting for a mutex or semaphore can start
  after its dependency was itself re-run and is no longer complete.
- For a job with policy `Always`, `restart()` queues the job before `queueChildren()`. The children's events can arrive
  when the job is already "waiting" again and be dropped as blocked.
- `ports: null` may produce one entry `{0 0}`: `json.Unmarshal` of `null` into an `int` succeeds (`ports.go:31-34`).
- Integer ports leave `HostPort` 0, so the "all tasks running" list may print `http://localhost:0` (`run.go:327`).

## Models and limits

Files are in `tla/`: `Probe`, `Port`, `Skip`, `Sched`, `Sema` (`.tla`), with a `.cfg` and TLC output `.out` per run.
`bash tla/all.sh` repeats all runs. `*_code` = code as written, except that the finding 3, 10, 11 and 12 runs already
include the repair named in their text. All runs with exit 0 explored their full bounded state space.

- Bounds: failure threshold 3 and at most 7 probes; sample ports {0, 1, 80, 8080, 65535}; times 0-4 with two targets;
  at most 3 tasks and 1 failure per schedule.
- `Sched` leaves out: bounded channel capacity, poison pills, shutdown, watcher events, mutexes, the UI server and real
  time. Deadlock and shutdown behaviour were therefore not checked.
- `sanity_*` runs are meant to be violated: they show that child C can start in the repaired models, so those do not
  pass vacuously.
- Container and Kubernetes execution were only read, not modelled.
- The first full run had a layout error in `Sched.tla` (evaluation errors in 6 runs). It was fixed and all runs were
  repeated; the results here are from the second run.

## Commands run

All in or below this directory. Java was run with `JAVA_TOOL_OPTIONS=-Djava.io.tmpdir=<this dir>/tla`.

1. `cat TASK.md; ls -laR . | head -100`
2. `date && cat -n dag.go dispatch.go probe.go task_node.go; cat -n run.go` (in `internal`)
3. `for f in types/... util/*.go verified/*/*.go; do echo; cat -n $f; done`
4. `for f in proc/*.go server.go types/env*.go types/vol* types/metadata.go; do echo; cat -n $f; done; ls -la /opt/vb2-tools/tla2tools.jar; which java`
5. `tail -n +45 dag.go; cat -n dispatch.go probe.go; cat -n task_node.go; sed -n 1,230p run.go | cat -n`
6. `awk 'NR>=230{printf "%d\t%s\n",NR,$0}' run.go`
7. `cat -n proc/container.go | sed -n 60,330p`
8. `cat -n proc/host.go; cat -n proc/proc.go; cat -n proc/noop.go; cat -n server.go; ls -la /opt/vb2-tools/; which java`
9. `cat -n proc/kubernetes.go | sed -n 40,400p; cat types/env*.go`
10. `mkdir -p tla`; `cat > ...` for the five `.tla` files, `run.sh` and `all.sh`; `export JAVA_TOOL_OPTIONS=...`; `time bash all.sh; date`
11. `tail -45 onfailure_code.out`
12. `sed -i -E ... Sched.tla` (layout fix); `bash all.sh`; `grep`/`tail` over the `.out` files
13. `grep -n ... probe.go; ls -A .. ../tla | head -60; date` (in `internal`)
14. `cat > REPORT.md`; `rm -rf tla/states`; `ls -A . tla`; `date`

`all.sh` calls `run.sh` 27 times. Each call writes a `.cfg` with `printf`, summarises the output with `grep`, and runs:

    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -metadir ./states/NAME -config NAME.cfg MODULE.tla

| Module | NAME |
|---|---|
| Probe | probe_code, probe_fix |
| Port | port_code, port_int, port_fix |
| Skip | skip_code, skip_dir, skip_fix |
| Sched | blocked_code, blocked_fix, stall_code, stall_fix, noports_code, noports_fix, onfailure_code, onfailure_fix, probefail_code, probefail_fix, logfile_code, logfile_fix, double_code, double_fix, sanity_jobs, sanity_stall, sanity_noports |
| Sema | sema_code, sema_fix |
