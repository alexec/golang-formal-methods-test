# Audit: scheduler and port parsing

Method: code reading, then Go tests written to state the expected behaviour (so a **FAIL is the evidence**), run with
`-race`; `testing/synctest` for `probeLoop`. Go 1.27.5, linux/amd64. No production file was changed.
Line numbers are for `internal/`. The race detector reported no data race in any run.

Limits: `RunSubgraph` starts an fsnotify watcher and real processes, which are not durably blocked in a synctest bubble,
so scheduler tests use real time. Docker and Kubernetes were not run. "Expected" comes from doc comments and field
descriptions in the code; where I had to infer intent, the finding says so.

## Confirmed: scheduler

### S1. A task starts while a dependency is still running (high)
- **Where:** `run.go:349-355`. `blocked = parent.blocked()` is overwritten for each parent, with no `break`, so only the last parent counts.
- **Input:** `child.dependencies: [slow, fast]`, `slow: sleep 1`, `fast` returns at once. Request `child`.
- **Expected:** order `fast,slow,child`. **Observed:** `fast,child`. The log says `task "child" is blocked by "slow"`, then child
  starts; kit then exits successfully and cancels `slow`.
- **Evidence:** `TestAuditChildStartsBeforeAllParents`, failed 9/9 (first run plus 8 repeats).

### S2. A child runs twice for one completion of its parents (high)
- **Where:** `run.go:554-566` with `426`. Phase becomes `succeeded` first; the generation is incremented only in `queueChildren`,
  after the `onSuccess` hook (and after the 3 s restart wait). A child started by another parent in that window records the old generation.
- **Schedule:** `child.dependencies: [b, a]`. `a` succeeds and its 1.5 s hook starts; `b` succeeds at 0.5 s and child starts;
  a's hook ends, generation goes up, the queued event looks fresh, so the running child is cancelled and started again.
- **Expected:** `start,end`. **Observed:** `start,start,end`.
- **Evidence:** `TestAuditChildRunsTwiceWithHook`, failed 9/9. `a` is last in the list, so S1 is not involved.

### S3. A probe failure does not restart the task, and the failure is lost (high)
- **Where:** `run.go:467-472`, `480-483`, `546-549`. The callback sets `failed` and calls `cancel()`. The run then sees a cancelled
  context, overwrites the phase with `cancelled` and returns before the restart code.
- **Expected:** `types/task.go:47` says of the liveness probe "it will be restarted if not". A failed `Never` service should make kit fail.
- **Observed:**
  - Service (default policy `Always`), liveness probe on a closed port, threshold 1: one run in 9 s, phase `cancelled`, kit stays up.
  - Service with `restartPolicy: Never` and a failing readiness probe: kit logs `exiting because task "svc" failed`, then `RunSubgraph` returns **nil**.
- **Evidence:** `TestAuditLivenessFailureRestarts`, `TestAuditReadinessFailureNeverPolicyExits`.

### S4. `restartPolicy: OnFailure` never restarts, and kit hangs (high)
- **Where:** `run.go:560` restarts only for `Always`; `run.go:288` exits only for `Never`. `OnFailure` (documented at `types/task.go:85`) gets neither.
- **Input:** job `exit 1`, `restartPolicy: OnFailure`. **Expected:** a restart. **Observed:** one run in 8 s, and kit does not exit until cancelled.
- **Evidence:** `TestAuditOnFailureRestarts`.

### S5. Cancelling a task that waits for a semaphore is reported as a failure (high)
- **Where:** `run.go:456-459`; the `Acquire` error is always mapped to `failed`, also when the context was cancelled.
- **Expected:** `cancelled`, as at line 546.
- **Observed, shutdown:** jobs `a` and `b` share a one-seat semaphore; cancel while one waits: `failed tasks: [b]`. By `run.go:265` this also
  selects the graph `onFailure` hook. Failed 9/9 (`TestAuditShutdownWhileWaitingForSemaphore`).
- **Observed, re-run:** change a watched file while `b` waits. The cancelled run marks `b` failed and kit can stop the whole workflow
  (`exiting because task "b" failed`). This one is a race with the new run setting `waiting`: failed on the first run and in 3 of 8 repeats
  (`TestAuditRerunWhileWaitingForSemaphore`).

### S6. A service that never became ready counts as ready once it stalls (high)
- **Where:** `task_node.go:182-187` turns `starting` into `stalled`; `verified/phase/phase.go:10` and `run.go:299-302` treat every stalled service as up.
- **Input:** `svc` with a port it never opens, `stalledTimeout: 500ms`; `job: sleep 1.5`; `child.dependencies: [job, svc]`.
  The default timeout is 30 s, so a quiet, slow-starting service is enough.
- **Expected:** child stays blocked. **Observed:** child runs and kit exits successfully.
- **Evidence:** `TestAuditStalledStartingServiceIsNotReady`, failed 9/9. `svc` is the last parent, so S1 is not involved.

### S7. A readiness probe is ignored for ordering when the service has no `ports` (medium)
- **Where:** `run.go:489-494` tests `t.Ports != nil` instead of whether there is a readiness probe.
- **Input:** service with only `readinessProbe` (closed port), and a dependent child.
- **Expected:** child waits. **Observed:** `svc` is `running` at once and child runs.
- **Evidence:** `TestAuditReadinessProbeWithoutPorts`, failed 9/9.

### S8. A run that was already cancelled still queues its children after it gets a mutex (medium)
- **Where:** `run.go:447` waits without looking at the context, and nothing checks it before `running`/`queueChildren` at `492-493`.
- **Schedule:** `svc` (no ports) waits for a mutex; its watched file changes; the holder releases the mutex.
- **Expected:** the cancelled run ends and child is queued once, by the new run. **Observed:** the cancelled run queues child too; child is
  started, cancelled and started again.
- **Evidence:** `TestAuditCancelledRunAfterMutexQueuesChildren` (seen in 1 run; not repeated).

### S9. Probe failures are counted in total, not consecutively (high)
- **Where:** `probe.go:45-50`; a success does not reset `failures`.
- **Expected:** `failureThreshold` is "minimum consecutive failures" (`types/probe.go`).
- **Input:** threshold 3, results `- + - + - +`. **Observed:** failure is reported at the third isolated failure. A long-lived
  service is therefore eventually cancelled, and by S3 not restarted.
- **Evidence:** `TestAuditProbeFailuresAreConsecutive` (synctest).

### S10. One failed readiness probe below the threshold restarts all children (medium)
- **Where:** `probe.go:48,52` with `run.go:477-479`. One failure resets `successes`; the next success reports ready again, which increments the generation.
- **Input:** service port closed for about 1 s, period 1 s, failure threshold 20 (default).
- **Expected:** no effect, as the service never left `running`. **Observed:** the running child is cancelled and restarted (2 runs).
- **Evidence:** `TestAuditProbeReadyReportedOnce` (synctest), `TestAudit2ReadinessBlipDoesNotRerunChildren` (end to end).

### S11. A hung HTTP server never fails its probe (medium)
- **Where:** `probe.go:30`; `http.Get` has neither a timeout nor the context, so the loop blocks in its first request.
- **Input:** a server that accepts the request and never answers, period 1 s, threshold 1.
- **Expected:** a failure. **Observed:** none 14 s after the first probe was due.
- **Evidence:** `TestAuditHungHTTPProbeFails`.

### S12. A job with `restartPolicy: Always` delays its children by 3 s (low)
- **Where:** `run.go:560-566`; `restart()` sleeps before `queueChildren()`. A slow `onSuccess` hook delays them the same way.
- **Observed:** child still `pending` 2 s after its only dependency succeeded. **Evidence:** `TestAudit2AlwaysJobChildStartsPromptly`.
  That children should start at once is my inference.

### S13. An `Always` service is not restarted if its log file cannot be created (low)
- **Where:** `run.go:510-514` returns without `restart()`, after the service was already announced as `running`.
- **Input:** `log: nodir/svc.log`. **Expected:** a retry or an exit. **Observed:** phase `failed`, one attempt, kit idles until cancelled.
- **Evidence:** `TestAudit2LogFileErrorIsRestarted`.

### S14. kit does not exit when the only requested task is a skipped service (low)
- **Where:** `run.go:305-310`; a `skipped` task with policy `Always` (the service default) stays in `pendingTasks`, though nothing will restart it.
- **Input:** request `svc`, skip `svc`. **Expected:** exit. **Observed:** `all requested tasks are running`, then idle.
- **Evidence:** `TestAuditSkippedServiceExits`. Intent inferred from the message at line 314.

### S15. A task is skipped although one target is out of date (medium)
- **Where:** `types/task.go:189-201` compares the **newest** target with the sources; the comment at 171 says all targets must be newer.
- **Input:** target `old` (2 h), source (1 h), target `new` (now). **Expected:** `Skip()` false. **Observed:** true.
- **Evidence:** `TestAuditSkipStaleTarget`.

### S16. Host processes get no termination grace period (medium)
- **Where:** `proc/host.go:35`; `exec.CommandContext` sends SIGKILL to the process on cancel, alongside the SIGTERM and wait in `stop()`.
- **Input:** a shell with a TERM trap that needs 0.3 s, grace period 2 s. **Expected:** the trap finishes. **Observed:** it does not.
- **Evidence:** `TestAuditGracefulTermination`; the same script passes with a plain SIGTERM (`TestAudit2TermControl`).

### S17. A watched file that is replaced by rename is no longer watched (medium)
- **Where:** `run.go:145` watches the file itself, and `161-178` handles only Write and Create.
- **Input:** `mv tmp src` (how many editors save), then a normal write to `src`. **Expected:** a re-run. **Observed:** none for either change.
- **Evidence:** `TestAudit2AtomicReplaceTriggersRerun`.

## Confirmed: ports

### P1. `"host:container"` is parsed the wrong way round (high)
- **Where:** `types/port.go:44-55` reads the first part as the container port; `String()` at line 66 writes the host port first.
- **Input:** `{containerPort: 80, hostPort: 8080}` marshals to `"8080:80"`, which parses as container 8080, host 80.
- **Expected:** a round trip. **Evidence:** `TestAuditPortRoundTrip`. The mismatch is certain; that the parser is the wrong side is
  inferred from `String()` and the Docker convention.

### P2. Out-of-range integer ports wrap silently (medium)
- **Where:** `types/ports.go:33`, `uint16(i)`. **Input → observed:** `65536` → 0, `70000` → 4464, `-1` → 65535.
- **Expected:** an error, as the string forms give. **Evidence:** `TestAuditPortsIntRange`.

### P3. `ports: null` adds port 0 and turns a job into a service (medium)
- **Where:** `types/ports.go:31-34`; `null` decodes into an int as 0 without an error.
- **Input:** `{"ports": null, "sh": "true"}`; an empty `ports:` key in YAML should reach this too (not tested). **Expected:** no ports, type Job.
  **Observed:** `[0]`, type Service. **Evidence:** `TestAuditPortsNull`.

### P4. An integer port is logged as `http://localhost:0` (low)
- **Where:** `run.go:327` prints `port.HostPort`, not `GetHostPort()`; `types/ports.go:33` leaves `HostPort` at 0.
  `Ports.Less` (`types/ports.go:13`) uses the raw field too.
- **Input:** `ports: 46149`. **Expected:** the real port. **Observed:** `- svc: http://localhost:0`.
- **Evidence:** `TestAuditRunningPortLog`, `TestAuditPortsIntHostPort`.

### P5. Two host ports for one container port: only the last is bound (low)
- **Where:** `proc/container.go:233` assigns instead of appending; `Ports.Map()` (`types/ports.go:62`) loses entries the same way.
- **Input:** 8080→80 and 8081→80. **Expected:** two bindings. **Observed:** only 8081. **Evidence:** `TestAuditTwoHostPortsForOneContainerPort`.

### P6. A list of integers is rejected (low, may be intended)
- **Where:** `types/port.go:31-34`. `ports: 8080` is accepted, but `ports: [8080]` fails with `cannot unmarshal number into Go value of type string`.
- **Evidence:** `TestAuditPortsIntList`. No text in the code says whether this form is supported.

## Hypotheses (from reading only, not tested)
- `probe.go:27`: the probe connection is never closed, so sockets stay open until garbage collection.
- `probe.go:18,57`: sleeps and dials ignore the context. A dial in flight at cancel can still call back and set a cancelled run to `running`.
- `server.go:72-78`: `/events` fills a 100-slot channel before anything reads it, so it would hang with more than 100 tasks.
- `run.go:158`: `watcher.Errors` is never read; an inotify error could block that watcher.
- `run.go:394-395`: `wg.Done` runs before the last poison-pill send, so a goroutine could block on `events` after shutdown.
  `TestAudit2NoGoroutineLeak` (60 one-task runs) did not show it.
- `proc/host.go:35`: `append(command[1:], h.Args...)` may write into the array shared with `wf.Tasks`; a race if a task runs as a hook and as a task together.

## Checked, nothing found
- Cycle detection and `Subgraph` (`dag.go`), by reading.
- Data races on phase, generation and cancel fields, in the schedules above.

## Files added
`internal/audit_test.go`, `internal/audit2_test.go`, `internal/types/audit_port_test.go`, `internal/types/audit_skip_test.go`,
`internal/proc/audit_ports_test.go`. All but `TestAudit2TermControl` and `TestAudit2NoGoroutineLeak` fail on the current code.

## Commands run
All in this directory. Go commands used `TMPDIR=$PWD/.tmp GOCACHE=$PWD/.gocache GOPROXY=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly`;
both directories were removed at the end. Output filters (`tail`, `sed`, `grep`, `cut`, `awk`, `sort`, `uniq`, `wc`) are left out of the `go` lines.

1. `cat TASK.md`; `ls -laR . | head -100`
2. `cat -n` / `sed -n` / `awk` to read `run.go dag.go dispatch.go task_node.go probe.go log_writer.go func_writer.go server.go terminal.go color.go`,
   `util/*.go`, `verified/*/*.go`, `proc/{host,noop,proc,container}.go`, and in `types/`: `port ports task spec strings tasks workflow* env* lifecycle probe named_task http_get_action tcp_socket_action task_type`
3. `head -12 go.mod`; `go version`; `nproc`
4. `grep -n -i port proc/kubernetes.go`; `grep -n -i port index.html | head -20`; `grep -rn 'sort\.\|\.Map()' --include=*.go .`
5. `mkdir -p .tmp .gocache`; `go vet ./...` (no findings)
6. `cat >` to write the test files; `gofmt -l internal`; `gofmt -w internal/audit_test.go internal/audit2_test.go`
7. `go test -race -timeout 120s ./internal/types -run Audit`
8. `go test -race -timeout 120s ./internal -run Audit > .tmp/out.txt` (before `audit2_test.go` existed)
9. `go test -race -timeout 120s ./internal/proc -run Audit`
10. `go test -race -v -timeout 120s ./internal -run Audit2`
11. `go test -race -count=5 -timeout 120s ./internal -run 'AuditChild|AuditStalled|AuditReadinessProbeWithout|SemaphoreX|AuditRerun|AuditShutdown'` (28 of 30 failed; not split by test)
12. `git status --short .` (not a git repository)
13. `sed -i` to correct the check in `TestAudit2LogFileErrorIsRestarted`, which had passed wrongly; `go test -race -timeout 60s ./internal -run Audit2LogFile`
14. `go test -race -v -count=8 -timeout 120s ./internal -run 'AuditChild|AuditStalled|AuditReadinessProbeWithout|AuditRerun|AuditShutdown' > .tmp/o2`
15. `ls internal internal/types | grep audit`; `ls logs internal/logs`; `grep -n` to check the line numbers in this report
16. `cat > REPORT.md`; `rm -rf .tmp .gocache`; `ls -A`; `sed -i` for two small corrections to this report
