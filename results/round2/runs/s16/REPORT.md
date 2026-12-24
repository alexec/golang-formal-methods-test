# Audit: scheduler and port parsing

Method: code reading, Go tests that state the required behaviour (a **failing test demonstrates a defect**),
`-race`, and one `testing/synctest` test for the stall state machine. End-to-end tests use real time, because
fsnotify and child processes are not durably blocking inside a synctest bubble.
No production file was changed. Added: `internal/audit_test.go`, `internal/types/audit_test.go`,
`audit-evidence/race-run.txt` (full `-race` run) and `audit-evidence/repeat-run.txt` (main tests, twice, no `-race`).

All five stated requirements are violated. The race detector reported no data races in the paths exercised.

| # | Defect | Location | Requirement |
|---|---|---|---|
| 1 | Queued runs are not abandoned | `internal/run.go:368,377-381` | 1 |
| 2 | Semaphore slot leaked on cancel and on log-file error | `internal/run.go:446,499-503,535-542` | 2 |
| 3 | Cycles with no root above them are accepted | `internal/dag.go:69` | 3 |
| 4 | Default readiness probe uses the container port | `internal/types/task.go:111` | 4 |
| 5 | Stalled-while-starting service counts as ready; output makes it `running` | `internal/task_node.go:71`, `internal/verified/phase/phase.go:10`, `internal/run.go:294` | 5 |
| 6 | Readiness probe ignored when the service has no ports | `internal/run.go:478-483` | 5 (related) |
| 7 | Cancelled semaphore wait recorded as failure; can abort the workflow | `internal/run.go:446-448` | other |
| 8 | Child of two parents can run twice | `internal/run.go:415-416,552-556` | other |
| 9 | Probe failure never leads to a restart | `internal/run.go:456-472,535-538` | other |
| 10 | HTTP probe has no timeout and ignores cancellation | `internal/probe.go:30,54` | other |
| 11 | TCP probe never closes its connection | `internal/probe.go:27` | other |
| 12 | Port JSON: out-of-range numbers wrap, `null` becomes port 0, `[8080]` rejected | `internal/types/ports.go:31-35`, `port.go:31-34` | port parsing |
| 13 | Numeric port announced as `localhost:0` | `internal/run.go:321` | port parsing |
| 14 | Children of a `restartPolicy: Always` job wait 3 s extra | `internal/run.go:553-556` | other |

## Confirmed: stated requirements

### 1. A run queued behind a stopping run is not abandoned
- **Cause:** a run registers its cancel function (line 381) only after it gets `node.mu` (line 377). `doCancel` (line 368) therefore cancels only the lock holder (again), never the runs waiting for the lock.
- **Schedule:** run 1 is active and takes 3 s to stop. Request run 2, then run 3 about 100 ms later.
- **Expected:** runs 1 and 3 execute. **Observed:** all three execute; run 2 runs to completion after it was superseded.
- **Consequence (derived from the code, not tested):** for a service, run 2 does not end, so run 3 waits behind it indefinitely and the stale run stays live. A second request that arrives before the first goroutine reaches line 381 is lost the same way.
- **Evidence:** `TestAuditQueuedRunSuperseded`: "want 2 executions (1 and 3), got 3" (3 of 3 executions of the test).

### 2. Semaphore slots leak
The only `Release` is at line 541, on the path where `p.Run` returned and the context is not cancelled. There is no `defer`.
- **(a) Cancelled run**, return at line 537. Input: `semaphores: {s: 1}`, a long job with `semaphore: s` and a watched file; change the file. Expected: the re-run starts. Observed: it stays at "waiting for semaphore" (8 s observed, and nothing can release the slot). `TestAuditSemaphoreReleasedOnCancel`.
- **(b) Log file cannot be created**, return at line 502. Input: task a with `log: no/such/dir/a.log`, `semaphore: s`, `restartPolicy: OnFailure`; task b also needs `s`. Expected: b runs after a fails. Observed: b never runs. `TestAuditSemaphoreReleasedOnLogFileError`.
- Both failed 3 of 3 times. The named mutex is released by `defer` and is not affected.

### 3. Some dependency cycles are accepted
- **Cause:** `findCycle` starts its search only from nodes with no parents. A cycle that no root leads into is never visited.
- **Expected:** an error before anything runs. **Observed** (`TestAuditCycles`):

| Input (task -> its dependencies) | Requested | Result |
|---|---|---|
| a->a | a | no error, hangs until cancelled, then returns nil |
| a->b, b->a | a | same |
| a->b, b->a, z->a | z | same |
| r, a->b, b->a | r | r **runs**, returns nil |
| r, a->r,b, b->a (control) | a | correctly refused |

### 4. Default readiness probe uses the container port
- **Input:** `ports: "80:8080"` (container 80, host 8080), no `readinessProbe`.
- **Expected:** TCP probe of 8080. **Observed:** TCP probe of 80.
- **Effect:** the service never becomes ready although its host port is open, or it is judged by an unrelated process on port 80.
- **Evidence:** `TestAuditDefaultReadinessPort` ("want host port 8080, got 80") and, end to end, `TestAuditDefaultReadinessUsesHostPort`.

### 5. A quiet service that is still starting is treated as ready
- **(a) Output after a quiet period.** `markStalled` writes "starting with no output for ...", but `unstall` tests `HasSuffix(message, "starting")`. That is never true, so the phase becomes `running`. Expected: `starting`.
- **(b) The quiet period alone.** `phase.Blocked("stalled", service)` is false and `run.go:294` counts `stalled` as complete, whichever phase came before. No output is needed.
- **Schedule:** svc has a readiness probe on a closed port and `stalledTimeout: 500ms`; for (a) it prints after 1 s. Then change a file watched by its dependent task.
- **Observed:** the dependent task runs and the engine logs "all requested tasks are running" although no probe ever passed.
- **Limit:** the stall does not itself queue children. They start through another event, such as a watched file or another parent.
- **Evidence:** `TestAuditOutputAfterQuietIsNotReady` (a), `TestAuditStalledStartingIsNotReady` (b), `TestAuditUnstallSynctest` (both, virtual time). Fixing only the string test leaves (b).

### 6. A configured readiness probe is ignored if the service has no `ports`
- **Input:** svc with `readinessProbe: tcp://localhost:<closed>` and no `ports`; child depends on svc.
- **Expected:** child waits for the probe. **Observed:** svc is set `running` ("no ports to expose") and the child runs at once, before the first probe. `TestAuditReadinessProbeWithoutPorts`.

## Confirmed: other defects

### 7. Cancelling a run that waits for a semaphore is recorded as a failure
- **Shutdown:** a holds the slot, b waits, cancel the context. Expected nil; observed `failed tasks: [b]`, every time. `TestAuditCancelWhileWaitingForSemaphoreIsNotFailure`.
- **Re-run:** change b's watched file while it waits. The old run is marked `failed`; if the main loop sees that before the new run sets `waiting`, and the policy is `Never` (the job default), the whole workflow is cancelled. This is a race: 5/10, 3/10 and 1/10 trials. `TestAuditSupersedeWhileWaitingForSemaphore`.

### 8. A child of two parents can run twice
- **Cause:** a parent publishes `succeeded` (line 552) before it increments `gen` (line 416, via line 556).
- **Schedule:** b sets `succeeded`; the main loop handles a's child event and starts c, recording b's old gen; b increments gen and queues c; `fresh` returns true, so c starts again.
- **Expected:** one run of c. **Observed:** two runs in 28/150 (`-race`), 54/150 and 32/150 trials with no-op parents. `TestAuditTwoParentsRunChildOnce`. The `skipped` (428-429) and readiness (467-468) paths have the same order.

### 9. A failed probe stops a task for good
- **Input:** service with default policy `Always` and a liveness probe that fails.
- **Expected:** a restart (the field comment at `types/task.go:47` says "it will be restarted if not"). **Observed:** `failed`, then overwritten by `cancelled`, and no restart in 10 s. The cancelled path returns before `restart()`. `TestAuditLivenessFailureRestarts`.
- The readiness callback has the same `cancel()` path (not tested separately).

### 10. HTTP probe has no timeout and is not bound to the run
- **Hung endpoint:** accepts but never answers, period 1 s, `failureThreshold: 1`. Expected a failure; observed no callback in 10 s.
- **After cancellation:** cancel the run during the request, then let the server answer 200. Observed `callback(true)` for the dead run. In `run.go:465-468` that callback sets `running` and queues children (consequence read from code).
- `TestAuditProbeCallbackAfterCancel`.

### 11. TCP probe leaks its connection
`net.Dial`'s connection is discarded without `Close`. The peer still saw it open 2 s after the probe; it closes only when garbage collected. A single-connection service can be blocked by it. `TestAuditTCPProbeClosesConn`.

### 12. Port JSON parsing (`TestAuditPortsParsing`)

| Input for `ports` | Expected | Observed |
|---|---|---|
| `65616` | error (the string `"65536"` is refused) | port 80 |
| `-1` | error | port 65535 |
| `null` | no ports | one port 0, so the task also becomes a service |
| `[8080]` | port 8080, as for `8080` and `["8080"]` | error "cannot unmarshal number" |

The first three are clear defects. The last is an inconsistency; there is no written rule that it must be accepted.
Correct: `8080`, `"8080"`, `"8080:9090"`, `"8080 9090:80"`, object form, and refusal of `"65536"`, `"80:65536"`, `"1:2:3"`, `"x"`, `"80:"`.

### 13. Wrong URL in the "running" message
`ports: 8080` leaves `HostPort` 0, and line 321 prints the raw field instead of `GetHostPort()`. Observed `- a: http://localhost:0`. `TestAuditRunningMessagePort`.

### 14. Children of an `Always` job start 3 s late
`restart()`, which sleeps 3 s, is called before `queueChildren()`. With 30 parent/child pairs, 0/30 children had started at 2 s and 30/30 at 5 s, although the parents succeeded at about 0 s. The delay is confirmed; that it is unintended is my judgement. `TestAuditAlwaysJobChildren`.

## Hypotheses (not confirmed)
- After #14's delay, the parent's restart event is queued before the child event. If the new parent run reaches `waiting` first, the child is blocked and its event dropped. Not observed in 30 pairs.
- A run cancelled while it waits for a named `mutex` is not woken (`run.go:437`). When it gets the mutex it continues with a cancelled context, truncates the log file and, for a service without ports, queues children.
- `watcher.Errors` is never read (`run.go:153-176`), so a watcher error could stop file watching. Editors that save by rename may also lose a watch placed on a single file.
- `StartServer` calls `wg.Add` in its own goroutine (`server.go:160`), which could race with `wg.Wait` on an early shutdown. The UI was not tested (`port` was 0).

## Not covered
Docker and Kubernetes execution (read only in part, not run), the web UI, env-file handling.

## Commands run
All in the audit directory. Go commands from `go vet` onward used
`GOCACHE=$PWD/.tmp/gocache GOTMPDIR=$PWD/.tmp/tmp TMPDIR=$PWD/.tmp/tmp GOPROXY=off GOTOOLCHAIN=local`.
The tool harness saved two over-long `cat` outputs outside this directory by itself; I did not open them and re-read the sources in parts.

1. `cat TASK.md && ls -laR . | head -100`
2. `cat -n run.go; cat -n dag.go dispatch.go probe.go task_node.go` (in `internal/`)
3. `for f in util/*.go verified/*/*.go types/... proc/{proc,host,noop}.go log_writer.go func_writer.go server.go; do cat -n $f; done; head -20 ../go.mod; go version` (once whole, then in three parts, adding `terminal.go`)
4. `cat -n proc/container.go proc/kubernetes.go types/env*.go`
5. `sed -n '60,330p' proc/container.go; grep -n -i "port" proc/kubernetes.go`
6. `cat -n types/env*.go types/volume*.go types/host_path.go types/named_task.go`
7. `cat internal/types/task_type.go; go env CGO_ENABLED GOMODCACHE GOFLAGS; which gcc; nproc; mkdir -p .tmp/gocache .tmp/tmp`
8. `cat > internal/audit_test.go`, `cat > internal/types/audit_test.go` (heredocs)
9. `go vet ./internal ./internal/types`
10. `go test -timeout 60s -run Audit ./internal/types`
11. `go test -race -c -o .tmp/audit.test ./internal`
12. `go test -race -timeout 120s -run Audit ./internal > .tmp/run1.txt`, then `grep`
13. `sed`, `tail`, `grep -c 'DATA RACE'` on `.tmp/run1.txt`
14. `go test -timeout 120s -count=2 -run 'QueuedRun|SemaphoreRel|WhileWaiting|Cycles|HostPort|Quiet|Stalled|Unstall|WithoutPorts|TwoParents' ./internal > .tmp/run2.txt`, then `grep`
15. `mkdir -p audit-evidence`, `mv` of the two outputs there, `rm -rf .tmp`
16. `cat > REPORT.md` (heredoc), then `grep -n` / `ls` to check line references
