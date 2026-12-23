# Audit: scheduler and port parsing

Technique: TLA+ models checked with TLC. No Go code was run and no production file was changed.
"Confirmed" means: TLC finds a counterexample in a model transcribed by hand from the cited lines, and
the same model with only the relevant repair enabled passes. It does not mean the fault was
reproduced in the running Go program. Models: `tla/*.tla`; configurations: `tla/cfg/`; full TLC output
and traces: `tla/out/`. `tla/all.sh` reruns everything.

## Summary

| # | Location | Defect | Requirement |
|---|---|---|---|
| 1 | `internal/probe.go:45-50` | Failure counter is not reset by a success | 1 (health checks) |
| 2 | `internal/run.go:351` | Only the last dependency decides if a task is blocked | 2 (dependencies) |
| 3 | `internal/run.go:489-493` | Service with a readiness probe but no ports counts as ready at once | 2 |
| 4 | `internal/verified/phase/phase.go:10-11` | Service that stalls while starting counts as ready | 2 |
| 5 | `internal/run.go:476-479`, `internal/probe.go:52-53` | Probe result of a cancelled run is applied to the next run | 2 |
| 6 | `internal/run.go:560` | `OnFailure` never restarts | 3 (restart) |
| 7 | `internal/run.go:470,482,502,546` | A failed probe prevents the restart, even with `Always` | 3 |
| 8 | `internal/run.go:510-514` | Log file error returns before the restart policy is read | 3 |
| 9 | `internal/types/port.go:44,54,66` | Host and container port swap on write and read | 4 (port round trip) |
| 10 | `internal/types/task.go:189-201` | Skip uses the newest output, not the oldest | 5 (up to date) |
| 11 | `internal/types/task.go:180` | Skip ignores changes to files inside a watched directory | 5 |
| 12 | `internal/types/ports.go:31-33` | Out-of-range integer port wraps silently | extra |
| 13 | `internal/run.go:456-458` | Re-run while waiting for a semaphore stops the whole workflow | extra |
| 14 | `internal/run.go:327` | URL is printed with port 0 | extra, minor |

## Confirmed findings

### 1. Health check failures are counted in total, not in a row
- Location: `internal/probe.go:45-50`. Success increments `successes` but leaves `failures` unchanged.
- Expected: failed only after `failureThreshold` consecutive failures.
- Observed: failed after that many failures in total since the last start.
- Input: `failureThreshold: 3`, `successThreshold: 1`, results `fail, fail, ok, fail`. The service is
  declared failed with one failure in a row. With the default of 20, a long-lived service with rare
  blips is eventually killed. This affects liveness and readiness probes.
- Evidence: `Probe.tla`, `out/probe_bug.txt`. Resetting the counter passes for all result sequences up
  to length 8 (`probe_fix`).

### 2. Only the last dependency is checked
- Location: `internal/run.go:351`. `blocked = parent.blocked()` overwrites the earlier result and the
  loop does not stop at a blocked parent.
- Expected: any blocked parent blocks the task. Observed: only the last entry in `dependencies` counts.
- Schedule: `c` has `dependencies: [p1, p2]`, both jobs. `p2` succeeds first and queues `c`. `p1` is
  still pending or running. The loop logs "blocked by p1", then overwrites the value and starts `c`.
- Evidence: `Deps.tla`, `out/deps_loop_bug.txt` (8 states). Passes with "any parent blocks".

### 3. Readiness probe is ignored for a service without ports
- Location: `internal/run.go:489-493`. If `t.Ports == nil`, the service is set to `running` and its
  children are queued, although a readiness probe was started at line 485.
- Expected: children wait for the probe. Observed: children start before the first probe.
- Input: `db: {sh: ..., readinessProbe: "tcp://localhost:5432"}` and `app: {dependencies: [db]}`.
- Evidence: `out/deps_noports_bug.txt`. Passes if a probed service starts in `starting`.

### 4. A service that stalls while starting unblocks its dependents
- Location: `internal/verified/phase/phase.go:10-11`, reached through `markStalled`
  (`internal/task_node.go:56-61`), which also turns `starting` into `stalled`.
- Expected: a service that was never ready blocks its dependents. Observed: `stalled` never blocks for
  a service. The completion check at `run.go:299-302` makes the same assumption.
- Schedule: `c` depends on service `p1` (with ports) and job `p2`. `p1` stays silent for 30 s (default
  `stalledTimeout`) while starting and becomes `stalled`. `p2` then succeeds and queues `c`, which
  starts although `p1` was never ready. A trigger is needed after the stall: another parent
  finishing, or a change to a file that `c` watches.
- Evidence: `out/deps_stall_bug.txt` (11 states, with defect 2 repaired). Passes if a service stalled
  from `starting` still blocks.

### 5. A late probe result is applied to the next run
- Location: `internal/probe.go:21-53` checks the context only before the probe, and the callbacks at
  `internal/run.go:476-484` (and 467-472) do not check it at all.
- Expected: results of a cancelled run are dropped. Observed: they change the shared node.
- Schedule: the probe of `p1` run 1 succeeds. Before its callback runs, a watched file changes and run 1
  is cancelled and ends. The callback then sets `running` and queues the children, so `c` starts while
  no instance of `p1` is ready.
- The window is narrow. A slow HTTP probe answered during graceful shutdown makes it wider.
- Evidence: `out/deps_stale_bug.txt` (14 states). Passes if results of superseded runs are discarded.

### 6. `restartPolicy: OnFailure` does nothing
- Location: `internal/run.go:560`. Only `"Always"` is compared; `OnFailure` is documented at
  `internal/types/task.go:85`.
- Expected: a new run after a failure. Observed: the goroutine returns and no run is queued. The main
  loop exits only for `Never` (`run.go:288`), so if this task is needed the workflow also hangs.
- Input: `{sh: "exit 1", restartPolicy: OnFailure}`.
- Evidence: `Restart.tla`, `out/restart_policy_bug.txt`. `Always` with a plain process failure passes
  (`restart_always_ok`), so the model does not reject working behaviour.

### 7. A failed probe prevents the restart
- Location: the probe callbacks call `cancel()` (`internal/run.go:470`, `482`). The run then treats this
  as a normal cancellation at line 546, or in `restart` at line 502.
- Expected: a service that fails its probe is restarted (also documented at `internal/types/task.go:47`).
  Observed: it is stopped for good, even with `Always`, the default for services.
- Schedule A: the process runs, the liveness probe reaches its threshold, the phase becomes `failed`, the
  context is cancelled, `p.Run` returns, line 546 sets `cancelled` and returns. No restart. The `failed`
  phase is also lost, so the final report may not list the failure.
- Schedule B: the process crashes by itself and `restart` waits 3 s. The probe loop is still active and
  reaches its threshold in that time. `cancel()` makes `restart` take the `ctx.Done()` branch. No restart.
- Evidence: `out/restart_probe_bug.txt` (A), `out/restart_probe_delay_bug.txt` (B). Passes when a probe
  failure is kept separate from an external cancellation.

### 8. A log file error skips the restart policy
- Location: `internal/run.go:510-514`.
- Expected: a task with `Always` or `OnFailure` is started again after this failure. Observed: phase
  `failed`, then return. The process was never started and no retry is queued.
- Input: `{sh: ..., log: missing-dir/a.log, restartPolicy: Always}`, where `missing-dir` does not exist
  yet. A service without ports has already queued its children at this point.
- Evidence: `out/restart_log_bug.txt`. Passes if this path also reaches the policy check.

### 9. A port mapping is swapped when written and read back
- Location: `internal/types/port.go`. `String` (line 66) writes `host:container`. `Unstring` (lines 44
  and 54) reads `container:host`.
- Expected: same ports. Observed: swapped. This affects `Port` and `Ports` JSON.
- Input: `{containerPort: 80, hostPort: 8080}` is written as `"8080:80"` and read as container 8080,
  host 80. TLC's minimal case is container 1, host 2.
- The code does not say which order is intended. Choose one and use it in both functions.
- Evidence: `Port.tla`, `out/port_bug.txt`. A consistent order passes for all pairs in a small range.
- Not counted as a defect: host port 0 is read back as an explicit host port equal to the container
  port. The effective mapping is the same.

### 10. A task is skipped when only one output is new
- Location: `internal/types/task.go:189-201`. The loop keeps the newest target time.
- Expected: skip only if the oldest output is newer than all sources. Observed: one new output is enough.
- Input: source time 1, `targets: [a, b]` with times 1 and 2. The task is skipped although `a` is stale.
- Evidence: `Skip.tla`, `out/skip_bug.txt`. Using the minimum passes, for soundness and completeness.

### 11. Edits inside a watched directory do not count
- Location: `internal/types/task.go:180`. `Skip` reads the time of the directory itself. The watcher
  (`internal/run.go:127-139`) treats a directory in `watch` as a whole tree.
- Expected: files in the directory are sources. Observed: writing to an existing file does not change
  the directory's time, so the task is skipped. The re-run triggered by the watcher is skipped too.
- Input: `watch: src`, `targets: out`. Directory time 1, `out` time 2, then `src/a.go` edited at time 2
  or later.
- Evidence: `out/skipdir_bug.txt` (defect 10 repaired). Passes if the held files are included. This
  relies on the usual POSIX rule for directory times, which is an assumption of the model.

### 12. Integer ports outside the valid range wrap
- Location: `internal/types/ports.go:31-33`, `uint16(i)` without a range check.
- Expected: an error, as the string form gives. Observed: `ports: 73616` becomes 8080 and `-1` becomes
  65535.
- Evidence: `out/portint_bug.txt` (`-1`). Passes with a range check.

### 13. A re-run during a semaphore wait can stop the workflow
- Location: `internal/run.go:456-458`. A cancelled `Acquire` is reported as `failed`.
- Expected: the old run is `cancelled` and the new run continues. Observed: the main loop can see
  `failed` with policy `Never` (the default for jobs) and cancel everything (`run.go:288-290`).
- Schedule: job A waits for a semaphore. A file watched by A changes, `doCancel` ends the wait, the phase
  becomes `failed`, and the main loop reads the poison pill before the new run sets `waiting`.
- Evidence: `Sema.tla`, `out/sema_bug.txt` (7 states). Passes if the phase is `cancelled`.

### 14. Port 0 in the printed URL (minor)
- Location: `internal/run.go:327` prints `port.HostPort`, not `GetHostPort()`.
- Input: `ports: 8080` (integer) or `{containerPort: 8080}`. Expected `http://localhost:8080`, observed
  `http://localhost:0`.
- Evidence: `out/porturl_bug.txt`.

## Hypotheses (not checked)
- `ports: null` may become one port `{0,0}`: `Ports.UnmarshalJSON` decodes `null` into an int without
  error. This depends on how the JSON library calls the method. The task would then be a service.
- `ports: [8080]` (integers in a list) appears to be rejected, although `ports: 8080` is accepted.
- `Skip` ignores a source that cannot be read (`task.go:181-183`), so a deleted source does not force a run.
- Two mappings with the same container port keep only the last one (`Ports.Map`, `container.createPorts`).
- A run cancelled while writing its outputs may leave partial files that are newer than the sources, so
  the next run is skipped.

## Limits
- The models are small: two parents and one child, at most two file changes, three runs in the restart
  model, probe sequences up to 8. Passing repaired models are evidence only within these bounds.
- Repaired `Deps.tla` passed for four parent combinations (6,226 to 13,882 distinct states). A separate
  check (`deps_reach`) shows that the child does start there, so the result is not vacuous.
- Repairs exist only in the models. Time is abstract: the 3 s delay and 30 s stall are possible steps, not clocks.
- Kubernetes port forwarding was only searched for port use. The UI, environment and hook code was not
  checked against a model.

## Commands run
All were run with the working directory inside this directory. `cat -n` was sometimes piped to `sed -n`.

1. `cat TASK.md`; `ls -laR . | head -80`
2. `cat -n run.go task_node.go dag.go dispatch.go probe.go` (in `internal`)
3. `cat -n types/port.go types/ports.go types/probe.go types/task.go types/tasks.go types/spec.go util/*.go types/strings.go`; `find verified -type f | xargs wc`
4. `cat -n proc/host.go proc/container.go proc/proc.go proc/noop.go`; `find verified -type f | xargs cat -n`; `ls /opt/vb2-tools`; `java -version`
5. `cat -n run.go | sed -n 64,340p`; `cat -n run.go | sed -n '341,700p'`
6. `cat -n task_node.go`, `dag.go`, `dispatch.go`, `probe.go`; `cat types/http_get_action.go types/tcp_socket_action.go types/lifecycle.go`
7. `grep -n -i "port" internal/proc/kubernetes.go | head -40`; `mkdir -p tla`; `cat > tla/<file>` for the models and scripts; `sed -i` on `Deps.tla` to add `TLC` to `EXTENDS`; `chmod +x *.sh`
8. `./all.sh`, which calls `run.sh` for 28 configurations. Each call runs, with `NAME` and `MODULE` as listed in `all.sh`:
   `java -XX:-UsePerfData -XX:+UseParallelGC -Djava.io.tmpdir=$PWD/tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -metadir tmp/NAME -config cfg/NAME.cfg MODULE.tla`
9. `grep -E ... out/NAME.txt | sed ...` to read the traces; `ls`; `du -sh tmp`
10. `rm -r tla/tmp` (TLC scratch files); `cat > REPORT.md`; `ls tla/out | wc -l`; `git status --short .`

The output of command 2 was too long, so the agent tool saved a copy outside this directory on its own.
That copy was not opened; the file was read again in parts (commands 5 and 6).
