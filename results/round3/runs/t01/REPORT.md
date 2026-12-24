# Audit of the workflow engine under `internal/`

Method: full read of the Go sources, then tests that assert the expected behaviour, so **a failing test is the
evidence for a defect**. Tests are in new files only: `internal/audit_test.go` (E), `internal/proc/audit_test.go` (P)
and `internal/types/audit_test.go` (T). Raw output of E and P is in `.audit/r*.txt`; output of T was not saved. No production file was changed.

Limits:
- Docker and Kubernetes findings were run against small fake HTTP servers in the test, not a real daemon or cluster.
- `-race` reported no data race in production code. One run (`r4.txt`) has two race reports; both are in my own
  synctest test (missing `synctest.Wait`), since fixed.
- "Expected" comes from field comments, code comments and messages in this tree. Where the intent is debatable, I say so.

## Confirmed: high impact

### 1. `log: /dev/null` makes every task that prints fail
`run.go:534`. `file.Sync()` returns EINVAL on `/dev/null`; the writer returns that error, so `cmd.Wait` fails.
- Input: `a: {sh: "echo hello", log: /dev/null}`. `task.go:41` documents `/dev/null` as a valid value.
- Expected: succeeds. Observed: `failed tasks: [a]`, `sync /dev/null: invalid argument`.
- Evidence: E `TestAuditLogDevNull`.

### 2. A failed probe stops the task for good, and the failure is lost
`run.go:465-470`, `478-481`, with `548-551`. The callback sets `failed` and cancels the run. `p.Run` then returns
an error with a cancelled ctx, so the phase becomes `cancelled` and the goroutine returns before `restart()`.
- Expected: "it will be restarted if not [alive]" (`probe.go:11`, `task.go:47`).
- Observed (a), policy Always, liveness on a closed port: started once in 10 s, stays `cancelled`; kit keeps running.
- Observed (b), policy Never: kit logs "exiting because task s failed", then `RunSubgraph` returns **nil**.
- Evidence: E `TestAuditLivenessNotRestarted`, `TestAuditLivenessFailureLost`. The readiness path is the same code
  shape; I did not run it separately.

### 3. Probes outlive the process they check
`run.go:471`, `483`. The run ctx is not cancelled when the process ends, so `probeLoop` goes on.
- (a) Service `exit 0`, policy Never, readiness on a closed port, threshold 2: phase goes `succeeded` -> `failed` 2 s
  later and the whole graph is stopped with an error. E `TestAuditProbeOutlivesTask`.
- (b) Service `exit 1`, liveness threshold 2, period 1 s: the probe fails during the 3 s restart delay, cancels the
  ctx, and `restart()` (`run.go:498-506`) gives up. Started once in 10 s. E `TestAuditProbeCancelsRestart`.

### 4. One failed readiness probe restarts all dependents
`probe.go:45-57`. Any failure resets `successes`, so the next success reaches the threshold again and calls
`callback(true)`, which calls `queueChildren` with a new gen (`run.go:475-477`).
- Input: threshold 20 (default), third probe returns 500, others 200.
- Expected: no state change below the failure threshold. Observed: callbacks `true@5s true@20s`; in the engine the
  running child is cancelled and started again.
- Evidence: E `TestAuditProbeBlipSynctest` (virtual time), `TestAuditReadinessBlipRestartsChildren` (real run; its
  first extra start is defect 5, the start at 01:32:00 is this one).

### 5. A service with a readiness probe but no `ports` is ready at once
`run.go:486-492`. Only `Ports` is tested, not the probe. The service is set `running` and children are queued
before the process starts; they are queued again when the probe succeeds.
- Input: service with `readinessProbe` on a closed port, child `c`. Expected: `c` waits. Observed: `c` runs.
- Evidence: E `TestAuditReadinessNoPorts`.

### 6. A service that stalls while starting counts as ready
`verified/phase/phase.go:10-11`, `run.go:299-302`. `stalled` is treated as `running`, but `markStalled` also
applies to `starting` (`task_node.go:56`).
- Schedule: `s` has a port that never opens, no output, `stalledTimeout: 200ms`; job `j` takes 1 s; `c` depends on both.
  `s` stalls, `j` succeeds and queues `c`. Expected: `c` blocked. Observed: `c` runs and kit exits with success.
- Evidence: E `TestAuditStalledStartingUnblocks`.

### 7. A child runs twice when a parent's `onSuccess` hook is slow
`run.go:556-572`. The parent is `succeeded` (non-blocking) before the hook, but its gen is increased only after it.
- Schedule: `a` succeeds, hook takes 1.5 s; `b` succeeds at 0.5 s and starts `c` (seen gen of `a` = 0); the hook
  ends, `a` gen = 1, the event is "fresh", and the running `c` is cancelled and started again.
- Expected: one start (`dispatch.go:12-15` states this goal). Observed: 2 starts.
- Evidence: E `TestAuditDiamondHookRunsTwice`. The 3 s restart delay of defect 8 opens the same window.

### 8. Children of a job with `restartPolicy: Always` wait for the restart delay
`run.go:569-572`. `restart()` blocks for 3 s and sends the restart event before `queueChildren()`.
- Input: `a: {sh: "sleep 0.3", restartPolicy: Always}`, `b` depends on `a`. Expected: `b` starts when `a` succeeds.
- Observed: `b` starts 3 s later, at the same time as the second run of `a`. E `TestAuditAlwaysJobChildren`.

### 9. Cancel while waiting for a semaphore is reported as a failure
`run.go:454-457`. A cancelled `Acquire` sets `failed`, not `cancelled`.
- (a) Interrupt with `a` and `b` on a one-seat semaphore: returns `failed tasks: [a]`, so `onFailure` hooks also apply.
  E `TestAuditSemaphoreCancelIsFailure`.
- (b) A watched file changes while the task waits: the superseded run sets `failed`, and if the main loop sees it before
  the new run sets `waiting`, the whole graph is stopped. Timing dependent: 3 of 8 runs.
  E `TestAuditSemaphoreWatchRerunKillsGraph`.

### 10. The termination grace period is not honoured
`proc/host.go:35`. `exec.CommandContext` sends SIGKILL to the process as soon as ctx is cancelled, beside the SIGTERM
of `stop()`.
- Input: a `trap ... TERM` handler that needs 0.5 s, grace 5 s. Expected: handler finishes.
- Observed: `signal: killed` after 2 ms, handler output missing. P `TestAuditHostGrace`.

### 11. Task processes can survive kit
`proc/host.go:56-62`. `Run` returns when the leader dies; the group SIGKILL is sent later by a goroutine nobody waits for.
- Input: a TERM-ignoring background child with redirected output, grace 3 s. Expected: dead after the grace period.
- Observed: kit exits first; the child is alive 5 s later. If kit stays up, the child is killed correctly.
- Evidence: E `TestAuditOrphanAfterExit`, P `TestAuditHostRunReturnsBeforeGroupIsDead`.

### 12. A UI port in use crashes kit and orphans its tasks
`server.go:171-173`. `panic` in a goroutine.
- Input: `port` already bound. Expected: an error and a clean stop. Observed: `panic: listen tcp ...: address already
  in use`; the task process is still alive afterwards. E `TestAuditPortInUse`.

### 13. `type: service` and `type: job` are accepted but do not work
`types/task_type.go:6-7`, `task.go:204-207`, `Validate` at `task.go:17`. The comment at `task.go:37` tells users to
write `"service"` or `"job"`; the constants are `Service` and `Job`, and nothing rejects or normalises other values.
- `type: service`: treated as "job running", so its child never starts. E `TestAuditLowercaseService`.
- `type: job`: not a job for `Blocked`, so with a second parent the child starts before this job ends.
  E `TestAuditLowercaseJob`.

### 14. `Skip()` ignores changes inside a watched directory
`types/task.go:179-187`. Only the mtime of the directory itself is read, while `run.go:127-142` watches it recursively.
- Input: `watch: src`, `targets: out`, `src/a.go` edited after `out` was built.
- Expected: run. Observed: `Skip()` is true, so the rebuild is skipped. T `TestAuditSkipDirectory`.

### 15. File watch misses common changes
`run.go:145`, `159-178`.
- (a) A watched *file* replaced by rename (atomic save, used by many editors): no re-run, and later writes to the path are
  missed too. E `TestAuditWatchAtomicSave`.
- (b) Delete in a watched directory: no re-run. E `TestAuditWatchDelete`.
- (c) `mkdir -p src/a/b/c`: only `src/a` is added, so writes to `src/a/b/c/f` are missed (`run.go:170-171`).
  E `TestAuditWatchNestedDirs`.

### 16. A cancelled container or Kubernetes run counts as success
`run.go:548` tests `err != nil &&`, but `proc/container.go:213-217` returns nil if the container exits 0 on SIGTERM and
`proc/kubernetes.go:401-403` always returns nil on cancel.
- Expected: `cancelled`. Observed: `succeeded`; for a k8s service that was never ready, an interrupt ran its `onSuccess`
  hook. By reading, a failed probe on such a task would also end as `succeeded` and queue children.
- Evidence: E `TestAuditK8sInterruptRunsOnSuccess`, P `TestAuditK8sCancelReturnsNil`, `TestAuditDockerCancelReturnsNil`.

### 17. The stop of an old container run can stop the new one
`proc/container.go:190-195`, `256-283`; trigger at `run.go:503` or `374`. After a run ends by itself, its goroutine still
waits for ctx. A restart cancels that ctx; `stop` then looks the container up **by name**, in parallel with the new run.
- Schedule: run 1 exits; `cancel()`; old stop's list request is slow; run 2 starts the same container; old stop stops it.
- Expected: run 2 lives. Observed: `POST .../stop` hits the new run, which returns `exit code 1`.
- Evidence: P `TestAuditDockerOldStopKillsNewRun`. The fake daemon forces the order; how often it occurs is not measured.

### 18. Image build and pull errors are ignored
`proc/container.go:94`, `141`. Docker reports these errors inside a 200 JSON stream, which is only copied to stdout.
- Input: a stream with `{"error":"RUN false returned 1"}`. Expected: the task fails. Observed: a container is created
  (from the old tag if there is one) and `Run` returns nil. P `TestAuditDockerBuildError`, `TestAuditDockerPullError`.

### 19. A changed image directory or workflow env does not take effect
`proc/container.go:46-47`, `65`, `78-79`. The hash covers only the `Task`; an existing container skips the build.
- (a) Dockerfile changed between two runs: 1 build, not 2. So `watch` on an image directory reruns old code.
  P `TestAuditDockerNoRebuild`.
- (b) Workflow `env` `A=1` -> `A=2`: old container reused. P `TestAuditDockerSpecEnvChange`. By reading, the same holds
  for envfile contents and volume host paths.

### 20. Kubernetes delete wait ignores cancel, so kit cannot stop
`proc/kubernetes.go:242-248`. The loop ends only on NotFound. After cancel, `Get` returns a ctx error for ever.
- Input: a changed object with a finalizer, then interrupt. Expected: return. Observed: still looping 10 s after cancel;
  `RunSubgraph` would block in `wg.Wait`. P `TestAuditK8sDeleteWaitIgnoresCancel`.

## Confirmed: medium or low impact

| # | Where | Input and observed behaviour | Expected | Test |
|---|---|---|---|---|
| 21 | `probe.go:30` | HTTP probe has no timeout. Server accepts but never answers: no failure after 20 s (period 1 s, threshold 1) | hung service detected | E `ProbeHang` |
| 22 | `probe.go:26-57` | ctx is not checked after the probe. Cancel with a probe in flight: `callback(true)` still runs, so an old run can change the phase of the new one | no callback after cancel | E `StaleProbeCallback` |
| 23 | `probe.go:27` | TCP probe never closes its connection: 5 open after 5 s. Go may free them at GC | closed each time | E `TCPProbeLeaksConn` |
| 24 | `server.go:72-77` | More than 100 tasks: `/events` fills a 100-slot channel before anyone reads it and hangs. 100 tasks work, 101 time out | stream starts | E `EventsOver100Tasks` |
| 25 | `server.go:120-134` | `/logs`: a line over 64 KiB gives a 500 and ends the stream | long line shown | E `LogLongLine` |
| 26 | `server.go:119-149` | `/logs`: `hel` then `lo\n` is sent as two events; after a re-run renames the log (`run.go:510`), the tail stays on the old file | whole lines, new run followed | E `LogTail` |
| 27 | `types/ports.go:31` | `ports: 70000` becomes 4464 and `-1` becomes 65535, silently | error, as for `"70000"` | T `PortsOutOfRange` |
| 28 | `types/ports.go:31`, `run.go:327` | `ports: 8080` leaves `HostPort` 0 (the string form sets it), and the log prints `http://localhost:0`. Object ports without `hostPort` take the same path. Probes and binds use `GetHostPort()` and are not affected | real port | T `PortsInteger`, E `PortZeroInMessage` |
| 29 | `types/port.go:31` | `ports: [8080]` is an error, though `ports: 8080` works | accepted | T `PortsIntegerList` |
| 30 | `types/envfile.go:10` | `envfile: .env` is an error: the named type loses `Strings.UnmarshalJSON`. Only a list works | accepted, as for other `Strings` fields and the "(e.g. .env)" comment | T `EnvfileString` |
| 31 | `types/probe.go:80-87` | `?period=500ms` becomes the 5 s default; `initialDelay=abc` gives no error | error, or the value used | T `ProbeSubSecond` |
| 32 | `types/strings.go:28-30` | `"echo a\nb c"` becomes `[echo a]`; the rest is dropped silently | error or all words | T `StringsMultiline` |
| 33 | `run.go:307-309` | Requested service in `tasksToSkip`: phase `skipped`, but policy Always keeps it pending and kit never exits | exit (comment at `run.go:276`) | E `SkippedServiceNeverExits` |
| 34 | `run.go:299-318` | Service with policy `Never` or `OnFailure`: kit stops it the moment it is running, "all requested tasks completed". May be intended for policy Never | keeps running | E `ServiceNeverIsKilled` |
| 35 | `proc/container.go:97` | `imagePullPolicy: IfNotPresent` always pulls, with no check for a local image, so it fails offline | pull only if absent | P `DockerIfNotPresent` |
| 36 | `proc/container.go:206` | `tty: true`: raw TTY logs go through `StdCopy`; all output lost, `Unrecognized input header` | output shown | P `DockerTTY` |
| 37 | `proc/container.go:242-252` | `volumeMounts` with an unknown name: no bind and no error | error | P `MissingVolume` |
| 38 | `proc/kubernetes.go:139-155` | Manifest with a trailing `---` or a comment-only first document: `groupVersion shouldn't be empty` | empty documents skipped | P `K8sControlAndEmptyDoc` |

Test names in the table omit the `TestAudit` prefix.

## Hypotheses (from reading only, not tested)

- `proc/kubernetes.go:192`, `203`: a Deployment without `matchLabels` or template labels gives a nil map; the write would
  panic and crash kit.
- `proc/kubernetes.go:306-311`, `346-351`: Load then Store is not atomic, so two pod events can start two forwards of one
  port; the loser then deletes the winner's key.
- `run.go:158-179`: `watcher.Errors` is never read, so a queue overflow may block the watcher for good.
- `run.go:198` / `server.go:160`: `wg.Add` runs in a new goroutine and can race with `wg.Wait` on a very early exit.
- `run.go:471`: probes start before an image pull or build, so a slow pull can use up the failure threshold.
- `proc/container.go:65-70`: a container that kit did not create but has the task's name is force-removed.
- `run.go:594-597`: an unknown lifecycle hook name is only logged when the hook is due, not rejected at start.
- `types/tasks.go:15-17`: duplicate names in the legacy task list silently replace each other.
- `server.go:31-34`: updates are dropped for a slow client, which can leave a stale phase in the UI.

## Commands run

All in `/home/user/w-8bd670a4` or below. `.audit/env.sh` set `GOCACHE`, `TMPDIR`, `GOTMPDIR` and `DOCKER_CONFIG` to paths
in `.audit/`, plus `GOPROXY=off`, `GOFLAGS=-mod=readonly`, `GOTOOLCHAIN=local`. The build cache, temp directory and
test binary were deleted at the end.
The agent tool itself stored three over-long command outputs outside this directory; I did not read them.

1. `cat TASK.md; ls -laR . | head -100`
2. `cat -n` / `awk` / `sed` / `head` over the Go files in `internal/` and `go.mod`; `go version`; `date`; `which docker`
3. `grep -n '^go \|toolchain' go.mod`; `mkdir -p .audit/tmp .audit/cache`; `cat >` to create the test files and `env.sh`
4. `go vet ./internal/...`
5. `go test -timeout 60s ./internal/types/`
6. `go test -race -c -o .audit/internal.test ./internal/`
7. `../.audit/internal.test -test.timeout 120s -test.skip 'Watch|Probe|Log|Events|Port|Readiness'` (`r1.txt`)
8. `../.audit/internal.test -test.timeout 120s -test.run 'Watch|Probe|Log|Events|Port|Readiness'` (`r2.txt`)
9. `go test -race -timeout 120s ./internal/proc/` (`r3.txt`)
10. `python3 -` (two scripts that edited my test files); `go vet ./internal/ ./internal/proc`
11. `go test -race -timeout 100s -run 'PortInUse$|Synctest|NoPorts|K8sInt|TailX' ./internal/` (`r4.txt`)
12. `go test -race -timeout 100s -count=8 -v -run 'SemaphoreWatch' ./internal/` (`r5.txt`)
13. `go test -race -timeout 60s -run 'IfNotP|GroupIsDead' ./internal/proc` (`r6.txt`); `ps -ef | grep -E 'sleep|trap'`
14. `go test -race -timeout 60s -run 'Orphan|Synctest|Control' -v ./internal/` (`r7.txt`; the orphan test passed here
    because its 1 s grace equalled the 1 s exit delay of `-race`)
15. `grep -c 'DATA RACE' .audit/r*.txt`; `gofmt -l internal`; `git status --short .` (not a repository); `grep`/`sed` on `phase.go`
16. `sed -i` (orphan test grace 1 s -> 3 s); `gofmt -w` on my three test files
17. `go test -race -timeout 60s -run 'Orphan' -v ./internal/` (`r8.txt`)
18. `grep -n 'func Test' ... | wc -l`; `cut`, `grep`, `head`, `tee` to view results
19. `rm -rf .audit/cache .audit/tmp .audit/internal.test`; `cat > REPORT.md`; `ls`; `sed -i` (one wording fix in REPORT.md)
