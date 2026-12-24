# Audit: scheduler and port parsing

Method: code reading, then Go tests that assert the expected behaviour, so **a failing test demonstrates a defect**.
Tests are in `internal/audit_test.go` (scheduler) and `internal/types/audit_port_test.go` (parsing, skip).
Toolchain: go1.27.5. No production file was changed.

- All tests ran under `-race`. No data race was reported in production code. Early runs reported races in my own test harness; these were fixed, and the last full scheduler run had none.
- `testing/synctest` was used only for `probeLoop`. Each `RunSubgraph` node owns an fsnotify watcher, whose blocked read stops a bubble's clock, so those tests use real time.
- HTTP probes use a fake `http.DefaultTransport`. Container and Kubernetes code was only read.
- S1, S2, S3, S6 and S11 also failed 5 out of 5 times without `-race`.

Where intent is a judgement call, the finding says so.

## Confirmed: scheduler

### S1. Only the last-listed dependency can block a task (high)
`internal/run.go:351`: `blocked = parent.blocked()` is overwritten on each iteration.
- Input: `child.dependencies: [slow, fast]`, `slow` = `sleep 1`, `fast` returns at once.
- Expected: child runs after both.
- Observed: the log says `task "child" is blocked by "slow"`, then child runs anyway. Kit exits with success and `slow` is **cancelled**. Order: `fast child`.
- Evidence: `TestAuditBlockedByAnyParent`.

### S2. A child runs twice when a sibling parent finishes during the first parent's hook (high)
`internal/run.go:426, 558, 566`: a parent becomes `succeeded` (unblocking children) before its hook runs, but its `gen` increases only after the hook. A child started in between records the old gen, so the later event looks fresh.
- Schedule: `a` succeeds and its `onSuccess` hook takes 1 s. `b` finishes at 0.3 s, so child starts. The hook ends, `a` queues child, and the running child is cancelled and started again.
- Expected: 1 run. Observed: 2 runs.
- Evidence: `TestAuditHookWindowRunsChildTwice` (dependencies `[b, a]`; both have succeeded when child starts, so this is separate from S1).

### S3. Cancellation while waiting for a semaphore is recorded as a failure (high)
`internal/run.go:456-457`: any `Acquire` error, including `context.Canceled`, sets `failed`.
- Schedule 1: semaphore size 1, `a` and `b` compete, kit is interrupted. Observed: `failed tasks: [a]`. Expected: `cancelled`, no error.
- Schedule 2: `b` waits and its watched file changes. Observed: `exiting because task "b" failed`, and the **whole workflow stops**. Expected: `b` is queued again.
- Evidence: `TestAuditSemaphoreCancelIsNotFailure`, `TestAuditSemaphoreRerunKeepsKitAlive`.

### S4. A failed probe stops the service permanently (high)
`internal/run.go:469-470` (liveness), same pattern for readiness at the `readiness probe failed` branch. The callback cancels the run; line 547 then replaces `failed` with `cancelled` and returns before the restart code.
- Input: service with default policy (`Always`), liveness probe fails once with threshold 1.
- Expected: restart (`types/task.go`: "it will be restarted if not").
- Observed: 1 start in 10 s, final phase `cancelled`, nil error.
- Evidence: `TestAuditLivenessFailureRestarts`. Readiness is by reading only.

### S5. Probes outlive the process they check (high)
The probe context is cancelled only when the task goroutine returns, which is after the hook and the 3 s restart delay. `probeLoop` (`internal/probe.go`) also does not check the context between a probe's result and its callback.
- **a. Lost restart.** Service exits with 1; its liveness probe reaches threshold 2 during the 3 s delay and cancels the restart. Observed: 1 start in 7 s. The control without a probe restarts every 3 s. Evidence: `TestAuditCrashRestartSurvivesLivenessProbe`, `TestAuditControlCrashRestarts`.
- **b. Dead service marked running.** Service exits at 1.5 s while a slow readiness request is in flight. Observed: phase goes `failed` then `running`, final `running`, so failure is lost and children are unblocked. Evidence: `TestAuditLateProbeOverwritesPhase`, `TestAuditProbeCallbackAfterCancel` (synctest).

### S6. `readinessProbe` does not gate children when the service has no `ports` (high)
`internal/run.go:489-493` checks `Ports`, not the readiness probe.
- Input: service with only a `readinessProbe`, and a child.
- Expected: child starts after readiness. Observed: child starts at once, then is killed and restarted when the probe succeeds.
- Evidence: `TestAuditReadinessWithoutPorts` (order `child ready child`).

### S7. One failed readiness check restarts all children (medium-high)
`internal/probe.go:48, 52`: one failure resets `successes`, so the next success calls the ready callback again, which increases `gen`.
- Input: probe results ok, fail, ok; failure threshold 20.
- Expected: no change. Observed: the running child is cancelled and restarted.
- Evidence: `TestAuditReadinessBlipRestartsChild`.

### S8. Probe failures are counted cumulatively, not consecutively (medium)
`internal/probe.go:47-49`: a success does not reset `failures`. `types/probe.go` documents "consecutive failures".
- Input: alternating fail/ok, threshold 3. Expected: never fails. Observed: fails on the third failure in total.
- Evidence: `TestAuditProbeFailuresAreConsecutive` (synctest).

### S9. `restartPolicy: OnFailure` never restarts, and kit does not exit (high)
`internal/run.go:560` restarts only for `Always`; line 288 exits only for `Never`. `OnFailure` is documented in `types/task.go`.
- Input: job `exit 1` with `OnFailure`. Observed: 1 run in 5 s, and kit idles until interrupted.
- Evidence: `TestAuditOnFailureRestarts`.

### S10. The documented `type: service` is not treated as a service (high)
`internal/types/task.go:205-206` returns the raw string; the constant is `"Service"`. The field comment documents `"service"` or `"job"`, and `Validate` accepts any value.
- Input: `{"type":"service","sh":"sleep 60"}`. Observed: `GetType()="service"`, restart policy `Never`, and all service comparisons are false.
- Evidence: `TestAuditDocumentedLowercaseType`.

### S11. A run cancelled while waiting for a mutex still proceeds (medium)
`internal/run.go:447`: `mu.Lock()` ignores the context and there is no check afterwards.
- Schedule: service `s` waits for a mutex, its watched file changes, then the mutex is released.
- Expected: the old run ends silently. Observed: the old run announces `running` (at which point it also calls `queueChildren`), starts a process attempt, then becomes `cancelled`; the new run follows.
- Evidence: `TestAuditCancelledMutexWaiterDoesNotRun`.

### S12. Children of a successful `Always` job wait for the restart delay (medium)
`internal/run.go:560-566`: `restart()` blocks for 3 s before `queueChildren()`.
- Input: `a` = `true` with `Always`, and a child. Expected: child starts when `a` succeeds. Observed: child still pending after 2 s; it starts at about 3 s.
- Evidence: `TestAuditAlwaysJobQueuesChildPromptly`, `TestAuditAlwaysJobChildLonger` (passes; shows the delay in its log).

### S13. A service with `restartPolicy: Never` is stopped as soon as it runs (medium, intent uncertain)
`internal/run.go:302, 307`: `running` counts as complete, and a policy other than `Always` removes it from the pending set.
- Observed: `exiting because all requested tasks completed` within 10 ms; the service is cancelled. `OnFailure` takes the same path by reading.
- Evidence: `TestAuditServiceNeverKeepsRunning`.

### S14. The termination grace period is not given to the main process (high)
`internal/proc/host.go:35`: `exec.CommandContext` sends SIGKILL to the process on cancel, at the same time as `stop` sends SIGTERM.
- Input: shell with a TERM trap that needs 0.5 s; grace period 3 s. Expected: trap finishes. Observed: killed within about 3 ms.
- Evidence: `TestAuditGracePeriod`; `TestAuditControlGracePeriod` shows that the same script finishes with SIGTERM alone.

### S15. TCP probes leak a connection per check (medium)
`internal/probe.go:27` discards the connection without closing it. Default readiness probes for `ports` use this path every 5 s.
- Observed: the peer sees no EOF 2 s after the check.
- Evidence: `TestAuditTCPProbeClosesConn`.

### S16. Replacing a watched file is missed, and so are later edits (medium)
`internal/run.go:161-169` handles only Write and Create. A file watched directly loses its inotify watch when it is replaced.
- Schedule: `watch: src`; rename `tmp` over `src` (a common editor save), then write `src`. Expected: re-run. Observed: neither change triggers one.
- Evidence: `TestAuditWatchAtomicSave`.

### S17. `targets` skip logic uses the newest target (high)
`internal/types/task.go:189-201`. The comment requires all targets to be newer than the newest source.
- Input: ages `old` 3 h, `src` 2 h, `new` 1 h; targets `[old, new]`. Expected: run. Observed: skipped.
- Evidence: `TestAuditSkipOneStaleTarget`.

### S18. Skip logic ignores files inside a watched directory (high)
`internal/types/task.go:180` checks only the directory's own mtime, although `watch` monitors directories recursively. Editing a file in place does not change that mtime.
- Input: `src/a` 1 h, `out` 2 h, `src/` 3 h. Expected: run. Observed: skipped.
- Evidence: `TestAuditSkipWatchedDirectory`.

## Confirmed: port parsing

### P1. Port strings are parsed and printed in opposite orders (high)
`internal/types/port.go:44, 54` parse `container:host`; line 66 prints `host:container`.
- Input: container 80, host 8080. Observed: prints `8080:80`, which parses as container 8080, host 80. Expected: a stable round trip.
- The defect is the inconsistency. Docker's order is `host:container`, which suggests that the parser is the wrong side.
- Evidence: `TestAuditPortStringRoundTrip`.

### P2. Out-of-range numeric ports wrap around (medium)
`internal/types/ports.go:33`: `uint16(i)` without a range check.
- Observed: `70000` becomes 4464, `65536` becomes 0, `-1` becomes 65535. The same values as strings are rejected.
- Evidence: `TestAuditPortsBareNumberRange`.

### P3. `ports: null` creates port 0 and turns a job into a service (medium)
`internal/types/ports.go:32-33`: `null` decodes into an `int` without error.
- Observed: `[0]`, type `Service`, readiness probe `tcp://localhost:0`. Expected: no ports.
- Evidence: `TestAuditPortsNull`.

### P4. A numeric port is listed as `http://localhost:0` (low)
`internal/run.go:327` prints `HostPort` instead of `GetHostPort()`. `Ports.Less` (`ports.go:13`) has the same flaw by reading.
- Input: `ports: 8080`. Evidence: `TestAuditRunningListsHostPort`.

### P5. Two host ports for one container port: the first is dropped (medium)
`internal/types/ports.go:62`; by reading, also `internal/proc/container.go:233`, which overwrites the binding slice.
- Input: container 80 on hosts 8080 and 8081. Observed: `map[80:8081]`, no error.
- Evidence: `TestAuditPortsMapKeepsBothHostPorts`.

### P6. Probe URLs with an invalid port are accepted (low)
`internal/types/probe.go:92` ignores the error (same pattern in `http_get_action.go:30`).
- Input: `tcp://localhost:70000`. Observed: silently probes 65535. Expected: error.
- Evidence: `TestAuditProbePortRange`.

### P7. A list of numeric ports is rejected (low, intent uncertain)
`internal/types/port.go:31`: `ports: 8080` works, but `ports: [8080, 9090]` gives `cannot unmarshal number into Go value of type string`. This may be an unsupported form rather than a bug.
- Evidence: `TestAuditPortsNumberList`.

## Hypotheses (from reading, not tested)

- HTTP probes have no timeout (`probe.go:30`), so an endpoint that accepts and hangs would never count as a failure.
- `queueChildren` for an `Always` job runs after its own restart event, so a new run may block the child again.
- `server.go`: `wg.Add` may race with `wg.Wait` on a very short run; `Shutdown` gets an already cancelled context; a busy UI port panics; `/events` blocks with more than 100 nodes.
- `watcher.Errors` is never read, so an fsnotify error could stall a watcher. Files created in a new nested directory before it is watched could be missed.
- `host.stop` sends SIGKILL to the process group after the grace period even when the process has ended, so a reused group id could be hit.

## Limits

- The time box ruled out exhaustive schedule exploration; absence of a finding is not proof of correctness.
- The first three source reads produced more output than the tool shows, so the tool saved copies outside this directory. I did not open those copies; I read the sources again in smaller parts.
- One shell control for S14 failed to produce a result and was replaced by the Go control test.

## Commands run

All from this directory or `internal/`. Test runs used `GOPROXY=off` and `TMPDIR=$PWD/.tmp` (removed at the end).

1. `cat TASK.md`; `ls -laR . | head -100`
2. `cat -n run.go dag.go task_node.go dispatch.go probe.go`
3. `for f in types/... util/*.go verified/*/*.go proc/... log_writer.go func_writer.go server.go terminal.go color.go ...; do echo "=== $f"; cat -n $f; done`
4. `cat go.mod | head -40`; `go version`; `go env GOPROXY GOFLAGS GOTOOLCHAIN`; `cat -n internal/proc/container.go internal/proc/kubernetes.go`; `GOFLAGS=-mod=mod GOPROXY=off go vet ./...`; `ls`
5. `ls -l go.mod go.sum`; `sed -n 50,300p internal/run.go`; `sed -n 300,640p internal/run.go`
6. `cat dag.go task_node.go dispatch.go probe.go util/*.go verified/*/*.go log_writer.go func_writer.go`
7. `sed -n 62,90p types/port.go`; `cat types/ports.go types/task.go types/tasks.go types/strings.go types/lifecycle.go`
8. `cat types/spec.go types/workflow*.go types/probe.go types/env*.go types/tcp* types/http* proc/host.go proc/proc.go proc/noop.go`
9. `cat server.go`; `sed -n 1,330p proc/container.go`
10. `GOPROXY=off go vet ./... | tail -20`; `ls -l`; `grep -n -i 'port' internal/proc/kubernetes.go`
11. `cat internal/terminal.go`; `mkdir -p .tmp`; `cat > internal/types/audit_port_test.go`; `cat > internal/audit_test.go`; `gofmt -l internal`
12. `go test -race -timeout 60s ./internal/types/ | grep -v '^\s*$'`
13. `go test -race -timeout 120s -run Audit ./internal/ > .tmp/run1.txt`; `grep` and `wc` on it
14. `cat internal/types/task_type.go`; `grep` on `.tmp/run1.txt`; `sed -i` on `internal/audit_test.go`; `cat >>` to both test files; `gofmt -w` on both test files
15. `go test -race -timeout 60s -run Lowercase ./internal/types/`
16. `go test -v -race -timeout 120s -run Audit ./internal/ > .tmp/run2.txt`; `cat .tmp/run2.txt | tr -d '\033'`
17. `python3 -I -` (edit `internal/audit_test.go`); `gofmt -l internal/audit_test.go`
18. `go test -v -race -timeout 120s -run Audit ./internal/ > .tmp/run3.txt`; `tr`, `sed`, `grep` on it
19. `python3 -I -` (edit `internal/audit_test.go`); `gofmt -l internal/audit_test.go`
20. `setsid sh -c "trap ... TERM; while ..." &`; `sleep 0.5`; `kill -TERM -$p`; `wait $p`; `cat order_ctl` (in `.tmp`; no result)
21. `go test -v -race -timeout 120s -run Audit ./internal/ > .tmp/run4.txt`; `grep`, `tr`, `sed` on it
22. `go test -count=5 -timeout 120s -run 'BlockedByAny|HookWindow|SemaphoreCancel|CancelledMutex|ReadinessWithout' ./internal/ | grep | sort | cut | uniq -c`
23. `go test -timeout 60s ./internal/types | grep -- '^---'`
24. `grep -nE` for line numbers in `internal/run.go`, `internal/probe.go`, `internal/terminal.go`, `internal/types/*.go`, `internal/proc/host.go`, `internal/proc/container.go`; `ls -la`; `date`
25. `python3 -I -` (edit `internal/audit_test.go`); `gofmt -l internal/audit_test.go`; `go vet ./internal/`
26. `go test -count=3 -timeout 60s -v -run 'GracePeriod' ./internal/ | grep -E '^---|killed before'`
27. `grep -n '^func TestAudit'` on both test files; `ls .tmp`; `ls -l internal internal/types | grep -v 'Dec 22 18:53'`
28. `rm -rf .tmp`; `cat > REPORT.md`; `sed -i` on `REPORT.md` (one hypothesis line removed); `ls -A`; `tail -3 REPORT.md`
