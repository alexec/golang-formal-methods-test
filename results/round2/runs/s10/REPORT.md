# Audit: scheduler and port parsing

Toolchain go1.27.5, offline. No production file was changed. Added tests:
`internal/audit_test.go` and `internal/types/audit_test.go`. They assert the *expected*
behaviour, so **they fail on this code by design**; each failure is a finding below.

Paths are relative to `internal/`. Everything under "Confirmed" was reproduced by running code.
`-race` reported no data race in any run; the scheduler defects are logical, not memory races.

## Confirmed: scheduler

### S1. Dependency cycles without an outside root are not detected; the engine hangs (high)
- `dag.go:69`: `findCycle` starts only from nodes that have no parents.
- Input: `a: {dependencies: [b]}, b: {dependencies: [a]}`, run `a`. Also `a` depending on itself, and `a -> x <-> y`.
- Expected: `dependency cycle detected`. Observed: no error, nothing starts, `RunSubgraph` idles until interrupted.
- Evidence: `TestCycle/{pair,self,tail}` fail. Control `control_root` (a cycle reachable from a root) is detected.

### S2. The semaphore is not released on cancel or on log-file error (high)
- `run.go:535-538` and `run.go:500-503` return before the only `Release`, at `run.go:540-542`.
- Input A: semaphore `s: 1`, job `a` with `semaphore: s` and `watch: [src]`. Edit `src` while `a` runs.
  Expected: `a` re-runs. Observed: the re-run waits for the seat its own previous run leaked, for ever (1 run, want 2).
  The same task without the semaphore re-runs.
- Input B: `a` has `log: nodir/x.log`, `restartPolicy: OnFailure` and shares `s` with `b`. `a` fails to create its log; `b` never starts.
- Evidence: `TestSemaphoreReleasedOnCancel/sem=true`, `TestSemaphoreReleasedOnLogFileError`.

### S3. Cancelling a task that waits for a semaphore marks it "failed" (high)
- `run.go:446-448`: every `Acquire` error, including `context.Canceled`, sets `failed`.
- Interrupt: `a` holds the seat, `b` waits, the user interrupts. Expected `nil` (other cancelled tasks are `cancelled`).
  Observed `failed tasks: [b]`, every time by construction. `TestInterruptWhileWaitingForSemaphore`.
- File change: edit a file watched by the waiting `b`. Expected: `b` is queued again. Observed: if the main loop handles the
  poison pill before the new run sets `waiting`, `run.go:283-285` ends the whole workflow with `failed tasks: [b]`.
  Timing-dependent: 19 of 60 concurrent workflows (`TestRerunWhileWaitingForSemaphoreStress`); the single-shot
  test passed in one run and failed in another.

### S4. A requested service with restartPolicy Never or OnFailure is stopped as soon as it runs (high)
- `run.go:294-304`: a `running` service is "complete", and any policy other than `Always` removes it from `pendingTasks`, so `run.go:308-312` cancels everything.
- Input: `a: {type: Service, restartPolicy: Never, sh: "exec sleep 30"}`.
- Expected: it stays up. Observed: "exiting because all requested tasks completed" within milliseconds, returns `nil`.
- Evidence: `TestServiceRestartNeverStaysUp/{Never,OnFailure}` fail; `Always` passes.

### S5. A probe failure stops the service, does not restart it, and hides the failure (high)
- `run.go:456-461` and `469-472` set `failed` and cancel the run's context. After `p.Run` returns, `run.go:535-538` treats that as a normal cancel: phase `cancelled`, no restart.
- Liveness: `type: Service`, default policy `Always`, probe on a closed port, `failureThreshold: 1`.
  Expected: restart (`types/task.go:47`: "it will be restarted if not"). Observed: 1 run in 8 s, process dead, engine still up. `TestLivenessFailureRestarts`.
- Readiness with `restartPolicy: Never`: expected a `failed tasks` error. Observed: the log says "exiting because task failed", then `RunSubgraph` returns `nil`, 5 of 5 runs. `TestReadinessFailureNeverReportsFailure`.

### S6. A readiness probe is ignored for gating if the service has no ports (high)
- `run.go:478-483`: `Ports == nil` sets `running` and queues children at once, even when a readiness probe is set.
- Input: `s: {readinessProbe: tcp://localhost:<closed>, sh: ...}`, `c` depends on `s`.
- Expected: `c` waits. Observed: `c` runs in about 3 ms and the workflow exits successfully. `TestReadinessProbeWithoutPortsGatesChildren`.

### S7. A probe can mark a dead service "running" and start its children (medium)
- `run.go:465-474`, `probe.go:20-59`: the run's context is still live during the 3 s restart back-off (`run.go:489-497`), and the callback does not check whether the process still runs.
- Schedule: readiness request sent at 1.0 s; process exits 1 at 1.5 s (`failed`); response arrives at 2.5 s.
- Expected: no change. Observed: `failed` -> `running "readiness probe succeeded"`, then child `c` runs and the workflow exits successfully. `TestStaleReadinessCallback`.

### S8. A child can be started twice for the same parent completions (medium)
- `run.go:552-556` with `415-417` (and `481-482`, `467-468`): the phase that unblocks children is published before `nextGen()`.
- Schedule: `c` depends on `p1`, `p2`. `p2` sets `succeeded`, gen still 0. The main loop handles `p1`'s child event, sees both parents
  done, starts `c` with gens `{p1:1, p2:0}`. `p2` then bumps its gen to 1 and queues `c`; `fresh` returns true; `c` is cancelled and run again.
- Expected: one run (the stated purpose of `dispatch.go:12-15`). Observed: two, side effects repeated.
- Evidence: without any forcing, 74 of 300 four-parent workflows ran the child more than once (`TestTwoParentsStress`, under `-race`).
  `TestTwoParentsRunChildOnce/slowlog=true` forces the order using only a slow log writer.

### S9. A "starting" service that stalls no longer blocks its children (medium)
- `task_node.go:59-60` turns `starting` into `stalled`; `verified/phase/phase.go:10-11` lets a stalled service through, without knowing it was never ready.
- Input: service with a closed port and `stalledTimeout: 500ms`; `c` depends on it and on a job that ends at 1.5 s.
- Expected: `c` waits. Observed: `c` runs. With `stalledTimeout: 60s` it correctly waits. `TestStalledStartingServiceBlocksChildren`.
- By the same mapping `run.go:294` counts such a service as up (read from code, not separately tested).

### S10. unstall never restores "starting" (medium)
- `task_node.go:71` tests `HasSuffix(Message, "starting")`, but `markStalled` writes `"starting with no output for ..."`: a prefix.
- Expected `starting -> stalled -> starting`. Observed `... -> running`, so one line of output makes an unready service count as running.
- Evidence: `TestUnstallRestoresStarting` (testing/synctest).

### S11. A superseded queued run is not cancelled (medium)
- `run.go:368` cancels only the last *registered* run; a run registers itself at `run.go:381`, after it has the node lock (`run.go:377`).
- Schedule: run 1 takes 3 s to stop; edit 1 queues run 2; edit 2 queues run 3 and `doCancel` hits run 1 again. Run 2 then runs in full, and run 3 after it.
- Expected 2 runs. Observed 3. `TestSupersededQueuedRunIsDropped`.

### S12. A job with restartPolicy Always holds back its children for the 3 s back-off (low)
- `run.go:553-556`: `restart()` sleeps before `queueChildren()`.
- Input: `p: {restartPolicy: Always, sh: "true"}`, `c` depends on `p`. Expected: `c` starts when `p` succeeds. Observed: `c` starts 3.0 s later. `TestRestartAlwaysJobQueuesChildrenPromptly`.

### S13. TCP probes leak a connection per attempt (medium)
- `probe.go:27` discards the `net.Conn` without closing it. Observed: the server side is still open 3 s after the probe (it stays so until GC, if any). `TestTCPProbeClosesConnection`.

### S14. A hung HTTP endpoint never fails a probe (medium)
- `probe.go:30`: `http.Get` has no timeout and no context, so `failureThreshold` is never reached.
- Input: handler that accepts and never answers, period 1 s, threshold 1. Observed: no callback in 20 s. `TestHTTPProbeHangCountsAsFailure`.

## Confirmed: ports

### P1. Integer ports are truncated to 16 bits (high)
- `types/ports.go:31-33`. `ports: 70000` -> 4464, `65536` -> 0, `-1` -> 65535. Expected: an error, as the string and object forms give. `TestPortsReject`.

### P2. `ports: null` (an empty `ports:` in YAML) becomes port 0 and turns a job into a service (medium)
- `types/ports.go:31-34`: `null` decodes into the int as 0 without an error.
- Input `{"sh":"true","ports":null}`. Expected: no ports, type Job. Observed: `ports=[0]`, type Service, hence restarted for ever and probed on port 0. `TestPortsNullMakesJob`, `TestPortsAccept/null`.

### P3. The default readiness probe dials the container port, not the host port (high)
- `types/task.go:111` uses `ContainerPort`; the probe dials `localhost` (`probe.go:27`), where only the host port is published (`proc/container.go:232-235`).
- Input `{"image":"nginx","ports":["80:8080"]}`. Expected 8080, observed 80. The service then never becomes ready, or is judged by whatever else listens on 80.
- Evidence: `TestDefaultReadinessProbeUsesHostPort` (the chosen port; no container was run).

### P4. Raw `HostPort` is used where the default should apply (low)
- `ports: 8080` and `{containerPort: 8080}` leave `HostPort` 0; `GetHostPort()` supplies the default, but two places skip it.
- `run.go:321` prints `http://localhost:0` (`TestRunningLogShowsPort`).
- `types/ports.go:13` sorts `9000` before `80:8080` (`TestLessUsesEffectiveHostPort`).

### P5. A container port mapped to two host ports keeps only the last (low)
- `types/ports.go:59-64`; the same overwrite is at `proc/container.go:233` (read, not run).
- Input `["80:8080","80:9090"]`. Expected both, or an error. Observed `map[80:9090]`. `TestSameContainerPortTwice`.

### P6. Port 0 and a missing container port are accepted (low)
- `types/port.go:18-60`. `"0"`, `0`, `"0:80"`, `[{}]`, `[{"hostPort":80}]` are accepted with container port 0; `"80:0"` silently means 80. Expected: rejected. `TestPortsReject`.

### P7. Invalid probe ports are silently replaced (medium)
- `types/probe.go:91-94` drops the `ParseUint` error. `tcp://localhost:70000` is accepted as port **65535**. Expected: an error. `TestProbePort`. `types/http_get_action.go:30` has the same pattern (read, not run).

## Confirmed behaviour, intent uncertain
- **I1.** `ports: [8080]` is rejected (`cannot unmarshal number into Go value of type string`) though `ports: 8080` and `["8080"]` work. `types/port.go:31-33`, `TestPortsAccept/[8080]`.
- **I2.** `type: service`, the spelling in the comment at `types/task.go:37`, is accepted but not equal to `"Service"` (`types/task_type.go:7`), so it silently acts as a job and its children never start. `TestLowerCaseType`.
- **I3.** Outside the two named areas: `proc/host.go:35` uses `exec.CommandContext`, which SIGKILLs the shell immediately on cancel, so the grace period in `host.stop` does not reach it. A 0.2 s SIGTERM handler with a 2 s grace period finished in 0 of 10 runs. `TestTerminationGrace`.

## Hypotheses (from reading only, not reproduced)
- H1. `watcher.Errors` is never read (`run.go:149-178`); one fsnotify error, e.g. queue overflow, may block the watcher and end file watching for that task.
- H2. `StartServer` calls `wg.Add(1)` from its own goroutine (`server.go:160`), which may run concurrently with `wg.Wait()` (`run.go:238`) on early cancel.
- H3. Stall and debounce timers are not all stopped on return; late callbacks can touch nodes or block on `events` after `RunSubgraph` ends.
- H4. A failed log-file creation returns without `restart()` (`run.go:500-503`), so an `Always`/`OnFailure` task stays failed. This may be deliberate.

## Checked, no defect found
- Port string round trip for all container ports 1..65535 with host ports 0, 1, same and 65535.
- String forms `"8080"`, `"80:8080 90"`, `["80:8080"]`; rejection of `"70000"`, `"-1"`, `"1:2:3"`, `"80:"`, `":80"`.

## Limits
- `RunSubgraph` always opens inotify watchers and host tasks run real processes. I judged that these would keep a synctest bubble
  from becoming idle, so engine tests use real time, and synctest covers only `TaskNode`. I did not test that judgement.
- The Docker and Kubernetes runners and the HTTP server were read, not run.
- Timing counts (19/60, 74/300) are from one run on this machine and will vary.

## Commands run
All in this directory. Go commands ran with `TMPDIR` and `GOTMPDIR` set to `./.tmp`, `GOCACHE=./.gocache`, `GOFLAGS=-mod=readonly`,
`GOPROXY=off`, `GOTOOLCHAIN=local`, `GOTELEMETRY=off`. Both directories were deleted at the end.

1. `cat TASK.md`; `ls -laR . | head -80`
2. `cat -n`, `sed -n`, `awk`, `head`, `ls` over `internal/**/*.go` (except `color.go`, `terminal.go` and some small types files, not reviewed) and `go.mod`; `go version`
3. `mkdir -p .tmp .gocache`; `cat > internal/audit_test.go`; `cat > internal/types/audit_test.go`
4. `sha256sum go.mod go.sum`; `df -h .`
5. `go test -race -timeout 120s ./internal/types/`
6. `go vet ./internal/`
7. `go test -race -c -o .tmp/internal.test ./internal/`
8. `../.tmp/internal.test -test.v -test.timeout 120s -test.skip 'Stress|Grace'` (from `internal/`)
9. `../.tmp/internal.test -test.v -test.timeout 120s -test.run 'Stress|Grace'` (from `internal/`)
10. `grep`, `wc` over the saved output; `git status --short .` (not a repository)
11. `cat internal/types/{task_type,named_task,workflow_v1}.go`; more `grep` over the output
12. `python3` inline script: corrected `"type":"service"` to `"Service"` in the tests, and added the semaphore stress and `TestLowerCaseType`
13. `go test -race -timeout 120s -v -run 'ServiceRestartNever|Liveness|Rerun|LowerCase|Superseded' ./internal/`
14. `grep` for `DATA RACE` and result lines; `sha256sum go.mod go.sum`; `find . -type f -newer TASK.md`; `rm -rf .tmp .gocache`; `ls -A`
15. `cat > REPORT.md`; `tail REPORT.md`

Note: two early `cat` outputs were too long, and the command harness saved copies outside this directory. I did not open them; I re-read the sources here.
