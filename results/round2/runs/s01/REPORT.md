# Audit: scheduler and port parsing

Go 1.27.5, offline, `-race`, `-timeout 120s`. No production file was changed. The tests are in
`internal/audit_test.go`, `internal/types/audit_test.go` and `internal/proc/audit_test.go`.
Each test asserts the *expected* behaviour, so **a failing test confirms the defect**. The test for each finding is named.

The race detector reported no data race in any run, including 10 runs with the UI server on (`TestControlServer`).
Controls that pass: `TestControlDiamond`, `TestControlServer`, `TestPortStringRoundTrip`, `TestCycleWithoutRoot/withRoot`,
`TestServiceOnFailureKeepsRunning/Always`. `TestPortsForms` only logs results.

"Expected" comes from code comments, type docs and names. Where that intent is open to argument, the finding says so.

## Confirmed: scheduler

### S1. A dependency cycle with no root is not detected; the workflow hangs
- **Where:** `internal/dag.go:69` (`findCycle` starts only from nodes with no parents).
- **Input:** `a: dependencies [a]`, or `a` depends on `b` and `b` depends on `a`.
- **Expected:** `dependency cycle detected: ...`. **Observed:** no error; no task is ever queued; `RunSubgraph` had not returned after 1 s. No event is queued that could end it.
- **Evidence:** `TestCycleWithoutRoot/self` and `/two` fail. `/withRoot` (same cycle, reachable from a root) passes.

### S2. The semaphore is not released on early exits
- **Where:** `internal/run.go:535-542` (cancelled run returns before `Release`) and `run.go:499-503` (log file error returns before `Release`). There is no `defer`.
- **Schedule A:** semaphore `s: 1`; task `a` holds `s` and runs; a watched file changes. The first run is cancelled and the second waits for `s` for ever.
- **Schedule B:** task `a` has `log: missing/a.log`, `restartPolicy: OnFailure`, and semaphore `s`; it fails. Task `c`, which also needs `s`, never starts.
- **Expected:** the seat is returned. **Observed:** A: 1 run after 5 s, last line `waiting for semaphore`. B: `c` still waiting after 4 s.
- **Evidence:** `TestSemaphoreReleasedOnCancelledRun`, `TestSemaphoreReleasedOnLogFileError`.

### S3. A cancelled semaphore wait is recorded as a task failure
- **Where:** `internal/run.go:446-448`.
- **Schedule A:** two tasks compete for one seat; the user shuts down. **Observed:** `failed tasks: [a]`. **Expected:** nil, as for other cancelled tasks.
- **Schedule B:** job `b` waits for the seat; its watched file changes. **Expected:** the new run replaces the old one. **Observed:** the old run is marked `failed`; if the main loop sees that before the new run sets `waiting`, the whole workflow exits with `failed tasks: [b]`.
- **Evidence:** `TestShutdownWhileWaitingForSemaphoreIsNotFailure`; `TestSupersededSemaphoreWaitIsNotFailure` (marked failed in 15 of 15 tries, workflow exited in 8 of 15).

### S4. A probe failure cancels the task for good: no restart, and the failure is hidden
- **Where:** `internal/run.go:456-461` and `469-472` (`cancel()`), then `run.go:535-538` (every cancelled run becomes `cancelled` and returns without a restart).
- **Expected:** `types/task.go:47`: "it will be restarted if not [alive]"; with `restartPolicy: Never`, a failed-task error.
- **Observed, three inputs:**
  - Service (default policy Always), liveness probe on a closed port, `failureThreshold: 1`: goes `failed` then `cancelled`; no restart in the next 8 s. (`TestLivenessFailureRestarts`)
  - Job (policy Never), same probe: log says "exiting because task "a" failed", but `RunSubgraph` returns **nil**, because `cancelled` replaced `failed`. (`TestLivenessFailureNeverIsReported`)
  - Service that exits 1, same probe: the probe loop keeps running in the 3 s restart delay (`run.go:489-496`), fails, and cancels the pending restart. Still 1 run after 8 s. (`TestCrashRestartSurvivesLiveness`)
- The readiness branch has the same code; it was read, not tested.

### S5. A service with `restartPolicy: Never` or `OnFailure` is stopped as soon as it is running
- **Where:** `internal/run.go:294-304` and `308-312` (a running service counts as complete and is removed from `pendingTasks`).
- **Input:** `type: Service, sh: "exec sleep 60", restartPolicy: OnFailure`, requested by name.
- **Expected:** it stays up until it exits. **Observed:** "exiting because all requested tasks completed", and the service is cancelled within milliseconds.
- **Evidence:** `TestServiceOnFailureKeepsRunning/Never` and `/OnFailure`.
- **Intent:** if "ready" was meant to be the end for such services, this is by design; the log message says otherwise.

### S6. A service that stalls while starting counts as ready
- **Where:** `internal/task_node.go:56-60` (`starting` becomes `stalled`), `internal/verified/phase/phase.go:10` and `internal/run.go:294` (a `stalled` service does not block and is complete).
- **Schedule:** `c` depends on `svc` (port never opens, no output for `stalledTimeout`) and on `slow`. `svc` stalls, then `slow` succeeds and queues `c`.
- **Expected:** `c` stays blocked. **Observed:** `c` runs, and the workflow exits as successful.
- **Evidence:** `TestStalledStartingServiceStillBlocks` (timeout set to 300 ms; the default is 30 s).

### S7. Output after a stall changes `starting` to `running`
- **Where:** `internal/task_node.go:71`. It tests `HasSuffix(Message, "starting")`, but line 59 writes `"starting with no output for ..."`, so the word is a prefix.
- **Schedule:** starting, 30 s of silence, one line of output.
- **Expected:** `starting`. **Observed:** `running`, so the service is treated as ready. This is separate from S6: fixing either one leaves the other.
- **Evidence:** `TestUnstallRestoresStarting` (`testing/synctest`, fake clock).

### S8. A readiness probe is ignored when the service has no `ports`
- **Where:** `internal/run.go:478-483`.
- **Input:** `a: {sh: "exec sleep 60", readinessProbe: tcp://localhost:<closed port>}`, `c` depends on `a`.
- **Expected:** `c` waits for the probe. **Observed:** `a` is `running` ("no ports to expose") at once and `c` runs. `GetType` itself treats a task with only a readiness probe as a service, so this input is supported.
- **Evidence:** `TestReadinessProbeWithoutPortsGatesChildren`.

### S9. A child with two parents can be run twice for one set of parent runs
- **Where:** `internal/run.go:552-556` with `run.go:416`: the phase becomes `succeeded` before `nextGen()`. (Also 428-429 and 467-468, by reading.)
- **Schedule:** p1 sets `succeeded`, gen still 0; p2 finishes and queues `c`; the main loop sees both parents unblocked, records p1 gen 0 and starts `c`; p1 then bumps its gen to 1 and queues `c`; `fresh` returns true, so `c` is cancelled and run again.
- **Expected:** one run; preventing this is the stated purpose of `dispatches.fresh` (`dispatch.go:12-15`).
- **Observed:** plain jobs: `c` ran twice in 90 of 1500 workflows under `-race`. With p1 `restartPolicy: Always` the window is the whole 3 s restart delay: `c` was cancelled and rerun by the late event, before p1's second run had succeeded.
- **Evidence:** `TestTwoParentsOneRunStress`, `TestTwoParentsOneRun`.

### S10. Children of an `Always` job wait for its 3 s restart delay
- **Where:** `internal/run.go:553-556` (`restart()` blocks before `queueChildren()`).
- **Input:** `p: {sh: "true", restartPolicy: Always}`, `c` depends on `p`.
- **Expected:** `c` is queued when `p` succeeds. **Observed:** `c` started after 3.015 s, just after `p` was told to restart.
- **Evidence:** `TestAlwaysJobQueuesChildrenPromptly`. See H1 for a possible worse result.

### S11. A probe from a cancelled run marks the next run ready
- **Where:** `internal/probe.go:30` and `53-54` (context not checked after the request), `internal/run.go:465-468`.
- **Schedule:** run 1's HTTP probe is in flight (server takes 2 s); a file change starts run 2; the old request returns 200. Every later probe gets 503.
- **Expected:** `c` stays blocked. **Observed:** run 2 becomes `running` ("readiness probe succeeded") and `c` starts.
- **Evidence:** `TestStaleProbeDoesNotMarkNewRunReady`.

### S12. An HTTP probe has no timeout and ignores cancellation
- **Where:** `internal/probe.go:30` (`http.Get`).
- **Input:** a server that accepts and never answers; period 1 s, `failureThreshold: 1`.
- **Expected:** a failure within a bounded time. **Observed:** no verdict after 15 s, and `probeLoop` was still running 2 s after its context was cancelled. A hung service therefore passes its liveness check.
- **Evidence:** `TestHungHTTPProbeFails`.

### S13. A TCP probe leaks one connection per period
- **Where:** `internal/probe.go:27` (the `net.Conn` is discarded).
- **Expected:** closed after each probe. **Observed:** 4 accepted, 0 closed in 4.5 s. (The Go finalizer may close them later, at some garbage collection.)
- **Evidence:** `TestProbeClosesConnections`.

### S14. A task is skipped although a file in its watched directory is newer than the target
- **Where:** `internal/types/task.go:177-185` (uses the directory's own mtime; editing a file does not change it). The watcher does walk directories (`run.go:124-139`).
- **Input:** `watch: [src]`, `targets: [out]`; edit `src/a` in place.
- **Expected:** the task runs. **Observed:** "src/a changed, re-running", then `skipped`.
- **Evidence:** `TestSkipSeesFilesInWatchedDir`.

### S15. Watching a single file stops after an atomic save
- **Where:** `internal/run.go:142` (watch on the file itself) and `156-176` (only Write and Create are handled; the watch is not added again).
- **Schedule:** write `src.tmp`, rename it over `src` (as many editors do), later write `src` in place.
- **Expected:** a rerun for each. **Observed:** no rerun for either; the watch is lost.
- **Evidence:** `TestWatchSurvivesAtomicSave`.

## Confirmed: ports

### P1. Out-of-range numeric ports wrap silently
- **Where:** `internal/types/ports.go:33` (`uint16(i)`).
- **Input and observed:** `ports: 70000` gives 4464, `65536` gives 0, `-1` gives 65535. **Expected:** an error, as for the string and object forms.
- **Evidence:** `TestPortsRejectOutOfRangeNumbers`.

### P2. `ports: null` becomes port 0
- **Where:** `internal/types/ports.go:31-34` (`null` decodes into an int without an error).
- **Input:** `{"sh":"true","ports":null}`, which is what an empty `ports:` key in YAML converts to.
- **Expected:** no ports, type Job. **Observed:** one port 0, type **Service**, readiness probe `tcp://localhost:0`.
- **Evidence:** `TestPortsNullIsEmpty`.

### P3. The default readiness probe uses the container port, not the host port
- **Where:** `internal/types/task.go:111`; the probe dials `localhost` (`probe.go:27`).
- **Input:** `image: nginx, ports: ["80:8080"]`. **Expected:** dial 8080, the published port (`proc/container.go:232-234`). **Observed:** the probe is built for port 80, so the service is not seen as ready, or another process on port 80 is mistaken for it.
- **Evidence:** `TestDefaultReadinessUsesHostPort` checks the probe port. No container was run.

### P4. Only the last host port is kept for a repeated container port
- **Where:** `internal/proc/container.go:233` (assigns the binding list instead of appending) and `internal/types/ports.go:62` (`Map` keyed by container port, used at `proc/kubernetes.go:260`).
- **Input:** `"80:8080 80:9090"`. **Expected:** both host ports, or an error. **Observed:** only 9090; 8080 is dropped silently.
- **Evidence:** `TestCreatePortsKeepsAllHostPorts`, `TestPortsMapKeepsAllHostPorts`.

### P5. The ready message prints `http://localhost:0`
- **Where:** `internal/run.go:321` (uses `HostPort`, not `GetHostPort()`).
- **Input:** `ports: 8080` as a number; by reading, also `{containerPort: 8080}`. **Expected:** the real port. **Observed:** ` - a: http://localhost:0`. The string form sets `HostPort`, so it is not affected.
- **Evidence:** `TestLogsRealHostPort`.

### P6. An invalid port in a probe URL is accepted and changed
- **Where:** `internal/types/probe.go:92` (error dropped; `ParseUint` returns its maximum on overflow). `http_get_action.go:30` has the same code (read only).
- **Input:** `tcp://localhost:70000`, `http://localhost:70000/healthz`. **Expected:** an error. **Observed:** port 65535 is probed.
- **Evidence:** `TestProbeRejectsBadPort`.

## Confirmed, next to the scope

### A1. The termination grace period is not honoured for host processes
- **Where:** `internal/proc/host.go:119`. `exec.CommandContext` sends SIGKILL to the process when the context ends, at the same time as `stop` sends SIGTERM (line 155).
- **Input:** a shell with a TERM trap that needs 0.5 s; grace period 3 s. **Expected:** the trap finishes. **Observed:** the process is dead about 2 ms after shutdown starts and the trap does not finish.
- **Evidence:** `TestGracePeriodHonoured`.

## Hypotheses (from reading; not confirmed)

- **H1.** In S10, the restart event is queued before the child event. If the new run of `p` sets `waiting` first, the child event is dropped as blocked, so a child could be delayed by further 3 s cycles. Not observed.
- **H2.** `mu.Lock()` at `run.go:437` ignores cancellation. A replaced run that gets the mutex later continues with a cancelled context, and a service without ports would set `running` and queue its children.
- **H3.** The log file error path (`run.go:499-503`) never calls `restart()`, so an `Always` service stays `failed`. The S2-B log is consistent with this, but no test isolates it.
- **H4.** A semaphore configured with 0 seats blocks its tasks for ever, with no validation error (`util/key_sema.go`).
- **H5.** After `RunSubgraph` returns, a task's deferred `events <- poisonPill` (`run.go:384`) or a debounce timer can block on a full channel and leak a goroutine.
- **H6.** `StartServer` calls `wg.Add(1)` in its own goroutine (`server.go`), possibly at the same time as `wg.Wait()`. The race detector did not report it in 10 runs.
- **H7.** Sub-second probe durations, such as `period=500ms`, truncate to 0 and become the 5 s default (`types/probe.go:85`).
- **H8.** Port 0 (`"0"`) is accepted and `[8080]` (a list of numbers) is rejected (both observed in `TestPortsForms`). Whether either is a defect depends on the intended format.

## Limits

- Docker and Kubernetes paths were not run; only `createPorts` was called.
- `testing/synctest` was used only for S7. Whole workflows use child processes, inotify and sockets, which stop the fake clock, so those tests use real time.
- The scheduler tests were run in three batches, not as one final run. After the last batch the test files were only reformatted with `gofmt` and checked with `go vet`.

## Commands run

All from `/home/user/w-884f8724`. Go commands had `TMPDIR=$PWD/.tmp GOPROXY=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local`.

1. `ls -laR . | head -80; cat TASK.md`
2. `cat -n internal/run.go` (then the same for `dag.go`, `task_node.go`, `dispatch.go`, `probe.go`)
3. `go version; ls -la internal/verified/*; for f in internal/verified/*/* internal/types/{...}.go internal/util/*.go internal/proc/{proc,host,noop}.go; do echo "=== $f"; cat -n $f; done`
4. `cat -n internal/proc/container.go; cat -n internal/proc/kubernetes.go; cat -n internal/server.go; cat -n internal/log_writer.go internal/func_writer.go internal/color.go internal/terminal.go; head -20 go.mod`
5. `cd internal/types && for f in port ports task strings; do echo "=== $f"; cat -n $f.go; done`
6. `cd internal/types && for f in tasks spec probe http_get_action tcp_socket_action workflow task_type envfile environ env_vars env_var; do echo "=== $f"; cat -n $f.go; done`
7. `cd internal && cat -n util/*.go proc/proc.go proc/host.go proc/noop.go server.go log_writer.go func_writer.go color.go terminal.go`
8. `cd internal && grep -n -i "port" proc/container.go proc/kubernetes.go; head -12 ../go.mod`
9. `mkdir -p .tmp`, and `cat > ... <<'EOF'` to create the three `audit_test.go` files
10. `date; go test -race -timeout 120s -v ./internal/types ./internal/proc > .tmp/types.log 2>&1; cat .tmp/types.log | head -90; date`
11. `go vet ./internal/`
12. `go test -race -timeout 120s -v -skip Stress ./internal > .tmp/sched.log 2>&1; grep -nE '...' .tmp/sched.log`
13. `go test -race -timeout 120s -v -run Stress ./internal > .tmp/stress.log 2>&1; tail -40 .tmp/stress.log; date`
14. `sed -n '12,40p;57,140p;142,190p;192,256p' .tmp/sched.log`
15. `python3 - <<'EOF'` (inline script: fixed the S11 test setup, added the S8, S3-B and server tests)
16. `gofmt -l internal`
17. `go test -race -timeout 120s -v -run 'Stale|ReadinessProbeW|Superseded|ControlServer' ./internal > .tmp/s2.log 2>&1; grep -vE '...' .tmp/s2.log | cut -c1-170 | head -150; grep -cE '...' .tmp/s2.log; grep -n '...' .tmp/s2.log; date; ls -a . internal`
18. `gofmt -w internal/audit_test.go internal/types/audit_test.go internal/proc/audit_test.go`
19. `go vet ./internal ./internal/types ./internal/proc && rm -rf .tmp`
20. `cat > REPORT.md <<'EOF'` (this file), then `ls -a . ; tail -3 REPORT.md`
