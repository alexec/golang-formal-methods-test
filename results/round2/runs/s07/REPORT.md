# Audit: scheduler and port parsing

All five requirements are violated. Confirmed findings each have a test that fails for the stated reason.
Production files were not changed. Added: `internal/audit_test.go`, `internal/types/audit_test.go`, and the
fuzz input `internal/types/testdata/fuzz/FuzzAuditPortString/d9992fcfa035bdaf`. The new tests fail by design.

| Requirement | Result | Findings |
|---|---|---|
| Failed only after N failed checks in a row | violated | 1 |
| Dependencies complete or ready before start | violated | 2, 3, 4 |
| Restart after failure | violated | 5, 6, 7 |
| Port mapping round trip | violated | 8 |
| Skip only if every output is newer than all sources | violated | 9, 10 |

## Confirmed: violations of the listed requirements

### 1. Health-check failures are counted in total, not in a row
- Where: `internal/probe.go:45-50`. A success does not reset `failures`.
- Input: `failureThreshold: 3`, check results F S F S F.
- Expected: no failure declared (longest streak is 1). Observed: failed at check 5.
- Evidence: `TestAuditProbeNonConsecutiveFailures` (synctest). Control: S F F F fails at check 4, correctly.

### 2. Only the last dependency in the list decides whether a task may start
- Where: `internal/run.go:349-355`. `blocked = parent.blocked()` overwrites the result for earlier parents.
- Input: `child` with `dependencies: [slow, fast]`; `slow` sleeps 1s, `fast` is `true`.
- Expected: `child` waits for `slow`. Observed: the log says `task "child" is blocked by "slow" (running)`, and
  `child` starts in the next line. The workflow then reports success and cancels `slow`.
- Evidence: `TestAuditDependencies/slow,fast`. Control: the order `[fast, slow]` passes.

### 3. A service that stalls before it is ready no longer blocks its dependants
- Where: `internal/task_node.go:56-61` turns `starting` into `stalled`; `internal/verified/phase/phase.go:10-11`
  treats every stalled service as up. `internal/run.go:299-302` makes the same assumption for completion.
- Schedule: `svc` never passes readiness and is silent for `stalledTimeout` (300ms in the test, 30s by default).
  `job` then succeeds and queues `child`, which has `dependencies: [job, svc]`.
- Expected: `child` stays blocked. Observed: `child` runs. `svc` is last in the list, so this is not finding 2.
- Evidence: `TestAuditStalledStartingServiceUnblocksChild`.

### 4. A late probe reply from a cancelled run marks the new run ready
- Where: `internal/probe.go:30,52-55` (request ignores `ctx`, and `ctx` is not rechecked before the callback);
  `internal/run.go:476-479` (callback does not check which run it belongs to).
- Schedule: run 1's readiness request is in flight; a watched file changes; run 2 starts; run 1's request returns 200.
- Expected: reply ignored. Observed: run 2 goes `starting` -> `running` and `child` starts, although every check of
  run 2 failed.
- Evidence: `TestAuditStaleReadinessProbe`.

### 5. `restartPolicy: OnFailure` never restarts
- Where: `internal/run.go:560`. Only `Always` is handled; `OnFailure` is documented at `internal/types/task.go:85`.
- Input: `sh: exit 1`, `restartPolicy: OnFailure`.
- Expected: a second run after the 3s delay. Observed: 1 run in 8s; the task stays `failed` and the workflow keeps running.
- Evidence: `TestAuditRestart/OnFailure-exit1`. Control: `Always` with `exit 1` restarts.

### 6. A service that fails a liveness or readiness probe is not restarted
- Where: `internal/run.go:469-470` and `481-482` cancel the run; `internal/run.go:546-549` then treats it as a normal
  cancellation and returns before the restart at line 560. `failed` is overwritten by `cancelled`.
- Input: `restartPolicy: Always` (also the default for services), probe always fails, `failureThreshold: 1`.
- Expected: restart (`internal/types/task.go:47`: "it will be restarted if not"). Observed: 1 run in 8s, final phase `cancelled`.
- Evidence: `TestAuditRestart/Always-liveness` and `/Always-readiness`.

### 7. A task that fails because its log file cannot be created is not restarted
- Where: `internal/run.go:510-514` returns before the restart code.
- Input: `log: nodir/t.log`, `restartPolicy: Always`; `nodir` is created 1s later.
- Expected: a retry, which would succeed. Observed: stays `failed`, 0 runs in 6s.
- Evidence: `TestAuditRestartAfterLogFileFailure`.

### 8. Writing a port mapping and reading it back swaps the two ports
- Where: `internal/types/port.go:66` writes `host:container`; `internal/types/port.go:42-56` reads `container:host`.
- Input: `{containerPort: 80, hostPort: 8080}`.
- Expected: the same mapping. Observed: written as `"8080:80"`, read as container 8080, host 80.
- Evidence: `TestAuditPortRoundTrip`, `FuzzAuditPortString`. Equal ports and an omitted host port keep their effective values.
- The code does not settle which order is intended. If it is `host:container` (Docker's order), the parser is the wrong
  side and every hand-written `"8080:80"` is mapped backwards.

### 9. One new output hides stale outputs
- Where: `internal/types/task.go:189-201` compares the newest target with the newest source; it needs the oldest target.
- Input: modification times `old`=T+0, `src`=T+1min, `new`=T+2min; targets `old`, `new`.
- Expected: run. Observed: `Skip()` is true.
- Evidence: `TestAuditSkip/one-stale-target`. Control: all targets newer is skipped, correctly.

### 10. Changes to files inside a watched directory are ignored by the skip check
- Where: `internal/types/task.go:179-187` checks only the directory's own modification time, which an in-place edit does
  not change. The file watcher does walk directories (`internal/run.go:127-142`).
- Input: `watch: src`, `targets: out`; `src`=T+0, `src/main.go`=T+10min, `out`=T+5min.
- Expected: run. Observed: `Skip()` is true.
- Evidence: `TestAuditSkip/file-in-watched-dir`.

## Confirmed: other defects

### 11. Cancelling a task that waits for a semaphore counts as a failure
- Where: `internal/run.go:456-458`. Cancellation is reported as `failed`.
- Schedule A: `a` holds the only seat, `b` waits, the workflow is interrupted. Expected: clean exit. Observed: `failed tasks: [b]`,
  in every run (`TestAuditSemaphoreShutdown`).
- Schedule B: a file watched by `b` changes while `b` waits. Expected: `b` is queued again. Observed: the whole workflow
  exits because `b` "failed". This is a race: 6, 6 and 4 of 10 attempts in three test runs (`TestAuditSemaphoreRetrigger`).

### 12. One tolerated readiness failure restarts all dependants
- Where: `internal/probe.go:47-53` reports ready again after any failure; `internal/run.go:479` queues the children again.
- Input: `failureThreshold: 3`, `successThreshold: 1`, results S F S S...
- Expected: no effect, since the service was never declared failed. Observed: the running `child` is cancelled and started again.
- Evidence: `TestAuditProbeReadyAgainAfterBlip`, `TestAuditReadinessBlipRestartsChild`.

### 13. A hanging HTTP endpoint never fails its health check
- Where: `internal/probe.go:30`. `http.Get` has no timeout or context, so the loop blocks.
- Input: endpoint that never answers, period 1s, `failureThreshold: 1`.
- Expected: declared failed. Observed: no callback in one hour of synctest time.
- Evidence: `TestAuditProbeHangingEndpoint`.

### 14. Out-of-range integer ports wrap around
- Where: `internal/types/ports.go:31-33`. Input: `ports: 70000`. Expected: an error, as for `"70000"`. Observed: port 4464.
- Evidence: `TestAuditPortsOutOfRangeInteger`.

### 15. `ports: null` creates port 0 and turns a job into a service
- Where: `internal/types/ports.go:31-33`. Expected: no ports. Observed: one port 0, type `Service`.
- Evidence: `TestAuditPortsNull`.

### 16. Integer ports are announced as `http://localhost:0`
- Where: `internal/run.go:327` prints `HostPort` instead of `GetHostPort()`. Input: `ports: 8080`.
- Evidence: `TestAuditIntegerPortLog`. Cosmetic.

## Confirmed behaviour, intent unclear
- **A service with `OnFailure` or `Never` is stopped as soon as it is ready** (`internal/run.go:299-318`). If it is the only
  requested task, the workflow exits and cancels it. Healthy service with `sleep 30`: stopped after 1.0s; `Always` keeps
  running (`TestAuditNonAlwaysServiceIsStoppedOnceReady`).
- **`type: service` in lower case is accepted but handled as neither service nor job.** The comment at
  `internal/types/task.go:37` gives that spelling, but the constants are `Service` and `Job`, and `Validate` does not
  check it. Its restart policy becomes `Never` (`TestAuditDocumentedLowerCaseType`).

## Hypotheses (from reading only, not tested)
- `internal/run.go:374-386`: a parent's phase stays `succeeded` between the main loop starting its re-run and the
  goroutine setting `waiting`. A child event handled in that gap could start the child on the old result.
- `internal/probe.go:27`: TCP probe connections are never closed, so they may accumulate until garbage collection.
- `internal/types/ports.go:59-65`, `internal/proc/container.go:233`: two host ports for one container port appear to keep
  only the last.
- `internal/run.go:161-169`: only write and create events are handled, so a directly watched file that an editor replaces
  by rename may stop being watched.

## Method and limits
- `probeLoop` was tested in `testing/synctest` with a fake HTTP transport. `RunSubgraph` was tested in real time with real
  `sh` processes, because its file watcher blocks in a system call, which stops synctest time.
- `-race` reported no race in production code on the schedules exercised. The first full run reported one race, caused by my test
  replacing `http.DefaultTransport`; it was fixed and did not recur in two further full runs.
- Two early test runs also had mistakes of mine (a synctest goroutine left running; the wrong case for `Service`), fixed
  before the results above. A test of liveness failure with `Never` was removed because the workflow exited before any probe ran.
- Not tested: container and Kubernetes execution, the web UI server, lifecycle hooks.
- Some output from my first three `cat` commands was too long and was saved by the tool outside this directory. I did not open
  those files; I read the sources again in parts.

## Commands run
All in this directory or `internal/`. Go commands used `TMPDIR=$PWD/.tmp GOCACHE=$PWD/.tmp/gocache GOPROXY=off GOFLAGS=-mod=readonly`.
Output filters (`grep`, `cut`, `head`, `tail`, `wc`) are left out where they only shortened output.

1. `cat TASK.md && ls -laR . | head -100`
2. `cat -n run.go; cat -n dag.go probe.go task_node.go dispatch.go`
3. `cat -n` / `cat` of `types/{port,ports,probe,task,tasks,strings,lifecycle,http_get_action,tcp_socket_action,workflow*,spec}.go`, `util/*.go`, `verified/*/*.go`, `proc/{proc,noop,host}.go`; `head -20 ../go.mod; go version`
4. `cat -n proc/container.go; cat -n proc/kubernetes.go; cat server.go`
5. `sed -n '64,330p' run.go | cat -n | sed ... | awk ...`
6. `awk 'NR>=330{print NR"\t"$0}' run.go`
7. `cat -n` of `dag.go probe.go task_node.go dispatch.go types/ports.go types/probe.go`; `sed -n '66,90p' types/port.go`
8. `cat -n` of `types/{task,tasks,strings,lifecycle,http_get_action,tcp_socket_action,workflow*,spec}.go`
9. `cat -n` of `util/*.go verified/*/*.go proc/{proc,noop,host}.go`; `head -30 ../go.mod`; `go version`; `grep -n -i port proc/container.go proc/kubernetes.go`
10. `mkdir -p .tmp`; `cat > internal/audit_test.go`; `cat > internal/types/audit_test.go`
11. `go test -race -timeout 120s -run Audit ./internal/types`
12. `go test -race -timeout 120s -run Audit ./internal > .tmp/out.txt`
13. `cat internal/types/task_type.go`; `sed -i` and `perl -0pi` on `internal/audit_test.go`; `gofmt -l internal`
14. `go test -race -timeout 120s -run Audit ./internal > .tmp/out.txt`
15. `gofmt -w internal/audit_test.go`; `cat -v .tmp/out.txt | sed ... | cut ... | sed -n '9,227p'`
16. `python3 -` (edit both test files); `gofmt -w internal/audit_test.go internal/types/audit_test.go`; `go vet ./internal ./internal/types`
17. `go test -v -race -timeout 120s -run Audit ./internal` (twice)
18. `go test -v -race -timeout 120s -run Audit ./internal/types`
19. `go test -timeout 120s -run '^$' -fuzz FuzzAuditPortString -fuzztime 10s ./internal/types`
20. `ls -R internal/types/testdata`; `git status --short .` (not a git repository)
21. `python3 -` (edit `internal/audit_test.go`); `gofmt -l internal/audit_test.go`
22. `go test -v -race -timeout 120s -run AuditNonAlways ./internal`
23. `grep -n '^func '` on both test files; `find . -newer go.mod -type f -not -path './.tmp/*'`
24. `rm -rf .tmp`; `cat > REPORT.md`
