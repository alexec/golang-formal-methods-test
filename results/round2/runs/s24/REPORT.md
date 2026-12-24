# Audit: scheduler and port parsing

Method: code reading, then Go tests written to assert the correct behaviour, so **a failing test shows a defect**.
The probe-counting test uses `testing/synctest` with a fake HTTP transport. The scheduler tests call the real
`RunSubgraph` with real processes, because subprocesses and fsnotify do not work in a synctest bubble.
Toolchain: go1.27.5, offline, `-race`. No production file was changed.

All five requirements are violated.

| Requirement | Result | Findings |
|---|---|---|
| Failed only after N failures in a row | violated | 1 |
| No start before all dependencies are complete or ready | violated | 2, 3, 4, 5, 6 |
| Restart on failure | violated | 7, 8, 9 |
| Port round trip | violated | 10 |
| Skip only if every output is newer than all sources | violated | 11, 12 |

Tests are in `internal/audit_probe_test.go`, `internal/audit_run_test.go` and `internal/types/audit_test.go`.
Run them with `./audit.sh -race ./internal/...`.

## Confirmed: violations of the listed requirements

### 1. Failed health checks are counted in total, not in a row
- **Where:** `internal/probe.go:45-50`. A success does not reset `failures`; a failure does reset `successes`.
- **Input:** threshold 3, check results `F F S F`.
- **Expected:** not failed (longest run of failures is 2). **Observed:** declared failed at check 4. `SFSFSFS`, which never has two failures in a row, is declared failed at check 6.
- **Evidence:** `TestAuditProbeConsecutiveFailures`. The controls `FFF` (fails at 3) and `FFSS` (never fails) pass.

### 2. Only the last listed dependency decides whether a task is blocked
- **Where:** `internal/run.go:349-355`. `blocked = parent.blocked()` overwrites the result for earlier parents.
- **Input:** `child` has `dependencies: [slow, fast]`; `slow` takes 1 s and `fast` ends at once.
- **Expected:** order `fast slow child`. **Observed:** `fast child`. The graph then exits as successful and `slow` is cancelled.
- **Evidence:** `TestAuditAllDepsBlock/slow_fast`. The control `[fast, slow]` passes.

### 3. A readiness probe is ignored when the service has no `ports`
- **Where:** `internal/run.go:488-494`. The test is `t.Ports != nil`, not "has a readiness probe". The service is set to `running` and its children are queued at once.
- **Input:** `svc` has a `readinessProbe` on a closed port and no `ports`; `c` depends on `svc`.
- **Expected:** `c` never starts. **Observed:** `c` starts immediately, before the first probe.
- **Evidence:** `TestAuditReadinessWithoutPorts`.

### 4. A service that stalls while starting counts as ready
- **Where:** `internal/verified/phase/phase.go:10-11` with `internal/task_node.go:53-63`. `starting` becomes `stalled`, and `Blocked("stalled", service)` is false. The same assumption is at `internal/run.go:299-302`.
- **Schedule:** `c` depends on `[job, svc]`. `svc` is never ready and prints nothing for `stalledTimeout` (200 ms in the test, 30 s by default). `job` succeeds after that and queues `c`.
- **Expected:** `c` stays blocked. **Observed:** `c` runs.
- **Evidence:** `TestAuditStalledStartingService/200ms`. The control with a 1 min stall timeout logs `task "c" is blocked by "svc" (starting)` and passes.

### 5. A late probe result marks a dead service as ready
- **Where:** `internal/probe.go:30,52-56` and `internal/run.go:476-484`. The request does not use `ctx`, and `ctx` is not checked between the end of the probe and the callback.
- **Schedule:** the probe starts at 1 s, the service exits with status 1 at 2 s, the probe answers 200 at 3 s.
- **Expected:** `svc` stays `failed` and its child does not start. **Observed:** `svc` goes `failed` -> `running` ("readiness probe succeeded"), the child runs, and the graph exits as successful.
- **Evidence:** `TestAuditLateProbeResult`, trace `dead child`.

### 6. A dependency that is being stopped for a re-run still counts as ready
- **Where:** `internal/run.go:374-389`. `doCancel()` leaves the phase at `running` until the old process has gone and the new run gets `node.mu`.
- **Schedule:** the watched file of `svc` changes, and its old process group needs 1 s to stop. 0.5 s later the watched file of `c` changes.
- **Expected:** `c` waits for the new `svc`. **Observed:** `c` starts at 17.026 s and the new `svc` run starts at 17.527 s. `c` is then killed and started again.
- **Evidence:** `TestAuditDependencyBeingReplaced`, trace `child svc child svc child`. Judge by the log times and the third word. The first `child svc` is only the normal race at startup of a service without probes, so this test's prefix assertion would also fail on that alone.

### 7. `restartPolicy: OnFailure` never restarts
- **Where:** `internal/run.go:560`. Only `"Always"` is handled, although `internal/types/task.go:85` documents `OnFailure`.
- **Input:** `sh: exit 1`, `restartPolicy: OnFailure`.
- **Expected:** started again after about 3 s. **Observed:** one run in 5 s; kit then stays idle until it is stopped.
- **Evidence:** `TestAuditRestartPolicy/OnFailure`. The control `Always` runs twice and passes.

### 8. A failed health check stops the service for good, and the failure is lost
- **Where:** `internal/run.go:467-472` and `480-483` (the callbacks call `cancel()`), then `546-549` (any cancelled context is treated as a normal exit: phase `cancelled`, return before the restart code).
- **Input A:** `restartPolicy: Always`, liveness probe on a closed port, threshold 1. **Expected:** restart, as `task.go:47` says. **Observed:** one run in 9 s.
- **Input B:** the same with `Never`. **Expected:** `RunSubgraph` returns an error. **Observed:** it logs "exiting because task failed", but `cancelled` overwrites `failed`, so it returns `nil` and no failure hook is selected.
- **Evidence:** `TestAuditRestartAfterLivenessFailure`, `TestAuditLivenessFailureReported`. Only liveness was run; the readiness callback has the same code.

### 9. No restart if the log file cannot be created
- **Where:** `internal/run.go:510-514`. It returns before the restart code.
- **Input:** `restartPolicy: Always`, `log: sub/a.log`; `sub/` is created 1 s later.
- **Expected:** a later attempt succeeds. **Observed:** the task stays `failed` and never runs.
- **Evidence:** `TestAuditRestartAfterLogFileError`.

### 10. Container port and host port are swapped by a round trip
- **Where:** `internal/types/port.go:66` writes `host:container`; `port.go:44-55` reads `container:host`.
- **Input:** `{containerPort: 80, hostPort: 8080}`.
- **Expected:** the same mapping. **Observed:** written as `"8080:80"`, read as container 8080, host 80.
- **Evidence:** `TestAuditPortRoundTrip`, `TestAuditPortsRoundTrip`. Equal ports survive. The code does not say which order is intended; Docker uses `host:container`, which would make the parser the wrong side.

### 11. One new output is enough to skip a task
- **Where:** `internal/types/task.go:189-201`. It compares the **newest** target with the newest source; it must use the oldest target.
- **Input:** target `old` (3 h old), source `src` (2 h), target `new` (1 h).
- **Expected:** `Skip() == false`. **Observed:** `true`, in either target order.
- **Evidence:** `TestAuditSkipOneStaleTarget`. The single-target controls pass.

### 12. Files inside a watched directory are ignored by the up-to-date check
- **Where:** `internal/types/task.go:179-187`. Only the mtime of the directory itself is read, but `run.go:127-139` watches directories recursively. Editing a file does not change the mtime of its directory.
- **Input:** `watch: [src]`, `src/main.go` 1 h old, `src/` 3 h old, target `out` 2 h old.
- **Expected:** run. **Observed:** skipped.
- **Evidence:** `TestAuditSkipDirectorySource`.

## Confirmed: other defects

### 13. One failed readiness check restarts the children
- **Where:** `internal/probe.go:48,52-53` with `internal/run.go:477-479`. After any single failure the next success calls the callback again, which raises the parent's gen and queues the children.
- **Input:** results `200, 200, 500, 200` with the default failure threshold of 20.
- **Expected:** the child runs once. **Observed:** the running child is killed and started again.
- **Evidence:** `TestAuditReadinessBlip`.

### 14. A child runs twice if a parent has an `onSuccess` hook
- **Where:** `internal/run.go:554-566`. The phase becomes `succeeded` before the hook, but `nextGen()` runs after it, so `dispatches.fresh` sees a newer gen for the same parent run.
- **Schedule:** `a` ends at once and has a 2 s hook; `b` ends at 1 s and queues `c`; at 2 s `a` queues `c` again.
- **Expected:** `c` runs once. **Observed:** `c` is killed and run again.
- **Evidence:** `TestAuditChildRunsOnceWithHook`.

### 15. A normal stop is reported as a failure if a task waits for a semaphore
- **Where:** `internal/run.go:456-458`. Cancellation is reported as `failed`.
- **Input:** `a` and `b` share a semaphore with one seat; the context is cancelled after 1 s.
- **Expected:** `nil`. **Observed:** `failed tasks: [a]` (whichever task was waiting).
- **Evidence:** `TestAuditCancelWhileWaitingForSemaphore`.

### 16. TCP probes leak a connection on each successful check
- **Where:** `internal/probe.go:27`. The connection is discarded and never closed.
- **Expected:** closed after the check. **Observed:** still open 3 s later. The garbage collector may close it eventually.
- **Evidence:** `TestAuditTCPProbeClosesConn`.

### 17. Integer ports are truncated without an error
- **Where:** `internal/types/ports.go:31-34`, `uint16(i)`.
- **Input / observed:** `ports: 70000` gives 4464, `-1` gives 65535, `65536` gives 0. **Expected:** an error, as for the string form.
- **Evidence:** `TestAuditPortsIntRange`.

### 18. `ports: null` becomes port 0
- **Where:** `internal/types/ports.go:31-34`. Decoding `null` into an int succeeds with 0.
- **Expected:** no ports. **Observed:** one port `{0, 0}`, which also turns a job into a service.
- **Evidence:** `TestAuditPortsNull`.

### 19. The printed service URL has port 0
- **Where:** `internal/run.go:327` uses `port.HostPort` and not `GetHostPort()`.
- **Input:** `ports: 45245` (integer form). **Expected:** `http://localhost:45245`. **Observed:** `http://localhost:0`.
- **Evidence:** `TestAuditRunningURL`.

## Observed, but the intended behaviour is unclear
- `restartPolicy: Always` on a job delays its children by the 3 s restart wait (`run.go:560-566`), and the job is queued to run again before they are. Test: `TestAuditAlwaysJobReleasesChildren` (child started at 3.2 s, parent succeeded at 0.2 s).
- `ports: [8080]` (list of integers) is rejected although `ports: 8080` is accepted. Test: `TestAuditPortsIntList`.

## Hypotheses (from reading only, not tested)
- In the `Always` job case above, the child event races with the job's new run. If the new run sets `waiting` first, the child is blocked and must wait for a later run; this could repeat.
- `http.Get` in `probe.go:30` has no timeout, so a server that accepts and never answers would never count as a failed check.
- `mu.Lock()` for a task mutex (`run.go:447`) cannot be cancelled, and `ctx` is not checked after it. A cancelled service without ports would still queue its children.
- `Skip()` ignores a source that cannot be read (`task.go:181-183`), so a source deleted after startup does not force a run.
- The watcher handles only Write and Create on the watched path. An editor that saves by rename may end the watch on a single file. `watcher.Errors` is never read.
- Two host ports for one container port: `Ports.Map` and `createPorts` keep only the last.

## Limits
- The race detector reported no data race in either `-race` run. That covers only the schedules that ran.
- The first full run of `./internal` completed in 68 s; all findings come from it and the `types` run. A second run of selected tests with `-count=4` hit the 120 s limit in its last iteration. Before that, the tests for findings 2, 3, 4, 5, 8, 14 and 15 failed 4 of 4 times, and the test for finding 6 failed 3 of 3 times.
- Not audited: Docker and Kubernetes execution, the web server, and environment handling.

## Commands run
All in this directory. Files were written with shell here-documents. `audit.sh` sets `TMPDIR` and `GOCACHE` inside this directory, `GOPROXY=off` and `GOFLAGS=-mod=readonly`, then runs `go test -timeout 120s "$@"`.

1. `cat TASK.md`; `ls -laR . | head -100`
2. `cat -n` on `internal/run.go`; on `dag.go dispatch.go probe.go task_node.go log_writer.go func_writer.go util/*.go verified/*/*.go proc/proc.go proc/host.go proc/noop.go server.go proc/container.go proc/kubernetes.go`; and on the files in `internal/types`
3. `head -20 go.mod`; `go version`
4. `cat terminal.go color.go`; `grep -n -i 'port' proc/container.go proc/kubernetes.go server.go | head -50`
5. `mkdir -p .tmp .gocache`; `cat > ...` for the three test files and `audit.sh`; `chmod +x audit.sh`
6. `./audit.sh -race ./internal/types | tail -60`
7. `./audit.sh -race -v ./internal > .tmp/run1.log`, then `grep`, `cut`, `tail`, `awk`, `sed` on that log
8. `./audit.sh -race -count=4 -run 'AllDeps|LivenessFailure|WithoutPorts|StalledStarting|LateProbe|Hook|Semaphore|Replaced' ./internal > .tmp/run2.log`, then `grep`, `sed`, `sort`, `uniq`, `tail` on that log
9. `rm -rf .tmp .gocache` (my own temporary files)
10. `cat > REPORT.md`; `ls -la . internal internal/types`
