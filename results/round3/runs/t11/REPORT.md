# Audit of the Go workflow engine under `internal/`

Method: code reading, then Go tests that assert the *expected* behaviour, so a FAIL shows the defect.
Tests ran against the unmodified production files, with real processes, loopback listeners, `-race`,
one `testing/synctest` test, and fake Docker and Kubernetes HTTP servers on loopback. No real Docker
daemon or cluster was used. Production files were not changed.

"Repeats": the tests for findings 2-17, 19-21, 23-25, 29 and 30 ran again with `-count=3` (without `-race`) and
failed 3 of 3 times, except where a finding says otherwise. The tests for 1, 18, 22 and 26-28 ran once or
as described.

Test files: `internal/audit_test.go` (A), `internal/audit_deadlock_test.go`,
`internal/audit_stack_test.go`, `internal/proc/audit_test.go` (P), `internal/proc/audit_group_test.go`,
`internal/types/audit_test.go` (T), `internal/util/audit_test.go` (U).

## Confirmed: high impact

### 1. The main loop deadlocks on its own `events` channel
- **Where:** `internal/run.go:386` (send), `run.go:92` (buffer of 2 x nodes).
- **Expected:** a graph of no-op jobs finishes, and cancel always stops kit.
- **Observed:** the main loop is the only reader of `events`, and it also sends to it. When task
  goroutines have filled the buffer, that send blocks for ever. The loop then never sees `ctx.Done()`,
  so kit cannot be cancelled either.
- **Input:** `root: {}` plus 10 tasks `cN: {dependencies: root}`, all requested.
- **Evidence:** `TestFanOutDeadlockStack` hung in round 9 of 25 (10 children) and round 20 of 25
  (40 children). The stack shows `RunSubgraph [chan send] run.go:386` with 5 and 35 task goroutines also
  blocked in send. `TestLayeredGraphNoDeadlock` (4 layers of 20) hung with and without `-race`.
  It depends on the schedule: 3 and 5 children, and up to 100 independent tasks, did not hang.

### 2. A child is not re-run when the parent with the lower run count succeeds again
- **Where:** `internal/dispatch.go:16-35` (`fresh`, `record`, `newest`), used at `run.go:365`.
- **Expected:** a new success of any parent re-runs the child.
- **Observed:** only the maximum generation over all parents is stored. A parent whose counter does not
  exceed that maximum is ignored, and the child keeps stale results.
- **Schedule:** `c` depends on `a` and `b`. All run once (1,1). Change a's watched file: gens (2,1), c
  runs. Change b's watched file: gens (2,2), the maximum is still 2, c does not run.
- **Evidence:** `TestSecondParentRerunIsNotLost`: "a ran 2, b ran 2, c ran 2 times; want c 3".
  `TestDispatchFresh` shows it on the type alone.

### 3. A mutex and a semaphore with the same name share one lock
- **Where:** `internal/util/key_lock.go:8` and `key_sema.go:27` (same `values` map); `run.go:449-470`.
- **Expected:** separate namespaces, as `mutex` and `semaphore` are separate fields.
- **Observed:** (a) a task with `mutex: db` and `semaphore: db` waits for itself for ever; (b) if the
  semaphore is used first with 2 seats, two holders can have mutex `db`; (c) if the mutex is used first,
  the semaphore has only 1 seat.
- **Input:** `semaphores: {db: 2}`, `a: {sh: "true", mutex: db, semaphore: db}`.
- **Evidence:** `TestMutexAndSemaphoreSameName` (stops at "waiting for semaphore");
  U `TestMutexIsExclusiveWhenSemaphoreHasSameName` for (b) and (c).

### 4. Cancelling a wait for a semaphore is reported as a task failure
- **Where:** `internal/run.go:464-466`. The mutex path at 452-454 correctly sets `cancelled`.
- **Expected:** a normal stop gives no failure, and a re-run request only restarts the wait.
- **Observed:** on shutdown the waiting task becomes `failed`, `RunSubgraph` returns an error and the
  graph `onFailure` hook runs. If a watched file changes during the wait, kit can exit with
  `failed tasks: [b]`.
- **Input:** `semaphores: {s: 1}`, two `sleep 60` tasks with `semaphore: s`, then cancel.
- **Evidence:** `TestSemaphoreWaitCancelled/shutdown`: "err=failed tasks: [a] ... hook ran=true", every
  run. The `/watch` case is a race: it failed in the first run (`-race`) and passed in the 3 repeats.
  The control `TestMutexWaitCancelledControl` passes.

### 5. A failed liveness probe never restarts the task, and its failure is lost
- **Where:** `internal/run.go:475-480` with `554-557`. The readiness callback at 488-491 has the same code.
- **Expected:** `types/task.go:47`: "it will be restarted if not" alive. With policy `Never`, kit fails.
- **Observed:** the callback sets `failed` and cancels the run. The run then sees its cancelled context,
  overwrites the phase with `cancelled` and returns before the restart code. A service stays down. With
  `Never`, kit exits with a nil error.
- **Input:** `sh: "exec sleep 60"`, `livenessProbe: "tcp://localhost:<closed>?initialDelay=1s&period=1s&failureThreshold=1"`.
- **Evidence:** `TestLivenessFailureRestarts/Always` (no restart in 9 s) and `/Never` (`err=<nil>`).
  The readiness path was not run separately.

### 6. Host processes get SIGKILL at once, so the grace period is not used
- **Where:** `internal/proc/host.go:35` (`exec.CommandContext`, whose default cancel is `Process.Kill`).
- **Expected:** SIGTERM, then up to `terminationGracePeriodSeconds`, then SIGKILL (`host.go:65-81`).
- **Observed:** on cancel `os/exec` kills the group leader immediately, in parallel with the SIGTERM.
- **Input:** a shell with a TERM trap that takes 0.3 s, grace 3 s; cancel after it is ready.
- **Evidence:** P `TestHostGracefulShutdown`: "signal: killed after 638.17µs (grace 3s)"; trap unfinished.

### 7. `Run` returns while members of the process group are alive
- **Where:** `internal/proc/host.go:56-62`.
- **Expected:** a stopped task has no live processes when `Run` returns.
- **Observed:** the later SIGKILL is in a goroutine that nobody waits for. A re-run can overlap the old
  children. If kit exits before the grace period ends, that SIGKILL cannot be sent.
- **Input:** a background child that ignores TERM and redirects its output; grace 1 s; cancel.
- **Evidence:** P `TestHostRunWaitsForGroup`, and `TestHostGroupKilledAfterGrace`: the child wrote 12 more
  lines in the 0.6 s after `Run` returned, and was killed only when the caller stayed alive. That kit's
  own exit orphans the child is an inference; no kit binary was run.

### 8. Children of a job with `restartPolicy: Always` never run
- **Where:** `internal/run.go:575-578`.
- **Expected:** the children run after the job succeeds.
- **Observed:** `restart()` waits 3 s and queues the job itself *before* `queueChildren()`. The main loop
  sets the job to `waiting`, so each child event is blocked. This repeats in each cycle.
- **Input:** `a: {sh: "echo x >> a.out", restartPolicy: Always}`, `c: {dependencies: a}`.
- **Evidence:** `TestRestartAlwaysJobRunsChildren`: "a succeeded 3 times, c never ran"; the log has
  `task "c" is blocked by "a" (waiting)`.

### 9. A probe outlives its run and changes the task after it ended
- **Where:** `internal/probe.go:20-59` (`time.Sleep(delay)` and the callback ignore the context).
- **Expected:** no probe or callback after the run's context is cancelled.
- **Observed:** the loop sleeps to the end, probes, and calls the callback. A finished task can go from
  `failed` to `running`, and its children start.
- **Schedule:** `svc` exits with 1 after 0.3 s; something else listens on its port; the first probe is at 1 s.
- **Evidence:** `TestStaleProbeChangesPhase` (log: `(failed) exit status 1`, then
  `(running) readiness probe succeeded`, then `queuing "c"`), `TestProbeStopsOnCancel`, and the synctest
  test `TestProbeCancelSynctest`: "loop ended 1m0s after cancel".

### 10. One tolerated readiness failure re-runs all children
- **Where:** `internal/probe.go:47-59`, `run.go:484-487`.
- **Expected:** failures below `failureThreshold` have no effect.
- **Observed:** one failure resets `successes`, so the next success equals the threshold again, calls
  `callback(true)`, increments the generation and queues the children again.
- **Schedule:** `failureThreshold=20`; HTTP replies 200, 503, 200.
- **Evidence:** `TestReadinessBlipDoesNotRerunChildren`: "c ran 2 times ... want 1".

### 11. A readiness probe is ignored when the service has no `ports`
- **Where:** `internal/run.go:497-502`.
- **Expected:** children wait for the explicit `readinessProbe`.
- **Observed:** the service is set to `running` ("no ports to expose") and the children start at once.
- **Input:** `svc: {sh: "exec sleep 60", readinessProbe: "tcp://localhost:<closed>"}`, `c: {dependencies: svc}`.
- **Evidence:** `TestReadinessProbeWithoutPorts`.

### 12. A service that stalls while starting counts as ready
- **Where:** `internal/verified/phase/phase.go:10-11`, `task_node.go:53-63`, `run.go:299-302`.
- **Expected:** `starting` blocks children, and no output does not make a service ready.
- **Observed:** `starting` becomes `stalled`, which does not block for a service. The old phase is only in
  the message text.
- **Input:** `svc` with a port that never opens and `stalledTimeout: 200ms`; `b: {sh: "sleep 1"}`;
  `c: {dependencies: svc b}`. The default timeout of 30 s gives the same path.
- **Evidence:** `TestStalledWhileStartingBlocks`: `c` ran, and kit reported success.

### 13. `log: /dev/null` makes the task fail
- **Where:** `internal/run.go:540` (`file.Sync()` error returned from the writer).
- **Expected:** `types/task.go:41` names `/dev/null` as a valid value.
- **Observed:** `sync /dev/null: invalid argument`; the task fails at its first output.
- **Input:** `a: {sh: "echo hi", log: /dev/null}`. **Evidence:** `TestLogDevNull`.

### 14. Changes in a watched directory are skipped when the task has `targets`
- **Where:** `internal/types/task.go:179-187` (`Skip` uses the mtime of the directory only).
- **Expected:** a source newer than the target causes a run. `run.go:127-139` watches directories
  recursively.
- **Observed:** changing the contents of a file does not change the directory's mtime, so the watch event
  arrives and the task is then `skipped`.
- **Input:** `a: {sh: "touch target", watch: src, targets: target}`; write to `src/f` after the first run.
- **Evidence:** `TestWatchedDirWithTargetRebuilds`: `src/f changed, re-running`, then `(skipped)`.

### 15. Kubernetes: the wait for deletion ignores cancel and errors
- **Where:** `internal/proc/kubernetes.go:242-248`.
- **Expected:** the loop ends when the context ends, or on a permanent error.
- **Observed:** only `NotFound` ends it. After cancel each `Get` returns a context error, so it loops for
  ever, and kit's shutdown waits for it (`run.go:242`).
- **Schedule:** a changed manifest, an object that stays (for example, with a finalizer), then cancel.
- **Evidence:** P `TestK8sDeleteWaitStopsOnCancel` (still looping 5 s after the context ended).

### 16. Kubernetes: a workload without `matchLabels` panics kit
- **Where:** `internal/proc/kubernetes.go:188-192`; the same pattern for template labels at 199-203.
- **Expected:** the label is added, or an error is returned.
- **Observed:** `panic: assignment to entry in nil map`.
- **Input:** a Deployment whose selector has only `matchExpressions`.
- **Evidence:** P `TestK8sMatchExpressions`. The template-label case is from reading only.

### 17. Docker: a failed image build is ignored
- **Where:** `internal/proc/container.go:94`.
- **Expected:** a build error fails the task.
- **Observed:** Docker reports build errors in the body of a 200 response. The code only copies the body to
  the output, then creates a container from the tag, which can be an old image.
- **Input:** a daemon reply of `{"errorDetail":...,"error":"RUN false returned 1"}`.
- **Evidence:** P `TestDockerBuildFailure`: "err=<nil>, container created=true" (fake daemon). The pull at
  line 141 has the same pattern; it was not tested.

## Confirmed: medium and low impact

### 18. An empty probe crashes kit
`internal/probe.go:44`, no check in `types/task.go:17`. **Input:** `livenessProbe: {initialDelaySeconds: 1}`.
**Expected:** a validation error. **Observed:** `panic: probe not supported` in a goroutine, which ends
the program. **Evidence:** `TestEmptyProbeDoesNotCrash`.

### 19. Watching a single file stops after a rename-save
`internal/run.go:145` and `161-178`. **Input:** `watch: w`, then twice write `w.tmp` and rename it to `w`
(as many editors do), then a plain write to `w`. **Expected:** re-runs. **Observed:** none at all: the
watch is on the old inode, and Remove/Rename events are ignored. **Evidence:** `TestWatchAtomicSave`.

### 20. New nested directories are not watched
`internal/run.go:170-171` adds only the created directory. **Input:** move a tree `new/deep` into the
watched `src`, then write `src/new/deep/f`. **Expected:** a re-run, as for directories present at start.
**Observed:** none. **Evidence:** `TestWatchNewNestedDir`.

### 21. `/events` hangs with more than 100 tasks
`internal/server.go:72-77`: the handler fills a channel of 100 before anything reads it.
**Expected:** a stream. **Observed:** 100 nodes respond, 101 nodes give no response.
**Evidence:** `TestEventsManyNodes`.

### 22. HTTP probes have no timeout
`internal/probe.go:32` (`http.Get`, no timeout or context). **Input:** a server that accepts and never
answers, period 1 s, `failureThreshold` 1. **Expected:** a failure is reported. **Observed:** none in 15 s, so a
hung service is never found. **Evidence:** `TestHTTPProbeTimesOut`.

### 23. TCP probes do not close their connections
`internal/probe.go:29` drops the `net.Conn`. **Expected:** the peer sees EOF. **Observed:** still open after 3 s;
one more descriptor per period until the garbage collector finalizes it.
**Evidence:** `TestProbeClosesConnections`.

### 24. The log view stops after a task is re-run
`internal/server.go:119-149` with `run.go:518`. `os.Create` truncates the log, but the reader keeps its old
offset. **Input:** 400 bytes read, then a second run writes 11 bytes. **Expected:** the new output is
streamed. **Observed:** it is not. **Evidence:** `TestLogTailAfterRestart`.

### 25. Wrong URL in the "all requested tasks are running" list
`internal/run.go:327` uses `port.HostPort`, not `GetHostPort()`. **Input:** `ports: 8080` as an integer, or an
object without `hostPort`. **Expected:** `http://localhost:8080`. **Observed:** `http://localhost:0`.
**Evidence:** `TestRunningURLUsesHostPort`.

### 26. The process panics if the UI port is in use
`internal/server.go:171-172`. **Input:** a port that is already bound. **Expected:** an error from
`RunSubgraph`. **Observed:** `panic: listen tcp ...: address already in use` in a goroutine, so running tasks are
not stopped in order. **Evidence:** `TestUIPortInUseDoesNotPanic`.

### 27. Data race when two tasks share a hook that has `args`
`internal/proc/host.go:35`: `append(command[1:], h.Args...)` can write into the array shared by all copies
of the task. **Input:** `h: {command: [echo, aa, bb], args: [cc]}` as `onSuccess` of 4 parallel tasks.
**Expected:** no race. **Observed:** `WARNING: DATA RACE` at `host.go:35`. The values written are equal, so no
wrong arguments were seen. **Evidence:** `TestSharedHookRace` with `-race`.

### 28. Configuration values are accepted wrongly or rejected
All by T, each with the input shown.

| Where (`internal/types/`) | Input | Expected | Observed |
|---|---|---|---|
| `ports.go:33` | `ports: 70000` / `-1` | error | port 4464 / 65535 |
| `ports.go:22`, `port.go:31` | `ports: [8080]` | port 8080, as for `ports: 8080` | JSON type error |
| `envfile.go:10` | `envfile: .env` | accepted, as other `Strings` fields and the field comment | type error: the defined type loses `UnmarshalJSON` |
| `envfile.go:16` | absolute `envfile` with `workingDir: app` | absolute path used | opens `app/abs/path` |
| `strings.go:30` | `"a b\nc d"` | 4 items or an error | second line dropped silently |
| `strings.go:28-33` | `""` or `null` | empty list | error `EOF` |
| `probe.go:84-87` | `?period=500ms` | 500 ms or an error | default of 5 s |
| `probe.go:80-86` | `?period=abc`, `?failureThreshold=x` | error | silent default |
| `probe.go:91-93` | `http://localhost:99999/` | error | port 65535 |
| `probe.go:72-76` | `http://example.com:80/` | error or that host | probes localhost |
| `probe.go:72-76` | `localhost:8080` | error | HTTP probe with scheme `localhost`, port 0 |
| `probe.go:72-79` | `http://localhost:80/health?full=1` | query sent | query dropped |

(`"a  b"` with two spaces also gives an extra empty item.)

### 29. `type: service` is accepted but is neither a service nor a job
`internal/types/task.go:204-207`; the comment at line 37 gives the lower-case names. **Input:**
`a: {type: service, sh: "exec sleep 60"}`, `c: {dependencies: a}`. **Expected:** a service, or a validation
error. **Observed:** `a` runs as "job running" and `c` never starts. **Evidence:** `TestLowercaseServiceType`
(failed 3 of 3 repeats).

### 30. Other container and manifest defects
All by P (fake servers or direct calls).

| Where (`internal/proc/`) | Input | Expected | Observed |
|---|---|---|---|
| `container.go:206` | `tty: true` | output shown | raw TTY stream parsed as framed; output lost |
| `container.go:97` | `imagePullPolicy: IfNotPresent` | check for the image first | always pulls |
| `container.go:46-47` | change workflow `env` A from 1 to 2 | container is made again | hash covers only the task; old container reused |
| `container.go:233` | container port 80 to host 8080 and 8081 | both bound | only 8081 |
| `container.go:242-251` | mount of an unknown volume | error | mount dropped silently |
| `kubernetes.go:139-152` | file that ends with `---` and a comment | empty document ignored | `groupVersion shouldn't be empty`; task fails |

## Behaviour confirmed, intent unclear

- **A service with `restartPolicy: Never` or `OnFailure` is stopped as soon as it is running**
  (`run.go:299-318`). kit logs "all requested tasks completed" and cancels it, with a nil error.
  `TestServiceNeverRestartKeepsRunning` shows it. The comment "Services are complete when running" may mean
  that this is intended, but then such a service cannot be used as a requested task.

## Hypotheses (from reading, not confirmed)

- `run.go:155-180` never reads `watcher.Errors`. In fsnotify that channel is unbuffered, so an error such
  as an inotify overflow would block its reader and stop all events for that task.
- `run.go:518-522`: if the log file cannot be created (task name with `/`, missing directory), the task
  stays `failed` with no restart and no `onFailure` hook, even with policy `Always`.
- `server.go:164` calls `Shutdown` with a context that is already cancelled, so the shutdown is not
  graceful. "context canceled" was seen in the test logs; no harm was shown.
- `server.go:160` calls `wg.Add` in a goroutine that can run at the same time as `wg.Wait` (`run.go:242`).
- `container.go:190-195` stops by container *name* in a goroutine. After a natural exit it could stop the
  container of the next run.
- `container.go:187-195`: if the context ends during `ContainerStart`, nothing stops a started container.
- `kubernetes.go:306-310` and `346-350` use `Load` then `Store`; two pod events could start two log tails
  or port-forwards.
- `types/task.go:153` resolves `envfile` with `workingDir`, which for an image is a path in the container.
- `semaphores: {x: 0}` is accepted, and a task that uses `x` would wait for ever.

## Checked, no defect found

- DAG cycle detection and subgraph selection, hook choice, and `=` splitting of variables (reading).
- 1 to 100 independent no-op tasks finish (`TestManyTasksNoDeadlock`).
- Output without a final newline reaches the log (`TestPartialLastLine`).
- TERM-ignoring group members are killed after the grace period if the caller stays alive.
- The race detector reported only finding 27.

## Limits

- The deadlock (1) and `/watch` in (4) depend on timing, so a passing run does not show a fix.
- The tests ran from 01:44 to 01:56 UTC, inside the 30-minute time box.
- Two early `cat` commands printed more than the tool shows. The tool saved the full text outside this
  directory by itself; it was not opened, and the files were read again in parts.

## Commands run

All in `/home/user/w-fd19f849` or a directory under it. Before each `go vet` or `go test`:
`export GOCACHE=$PWD/.audit/gocache TMPDIR=$PWD/.audit/tmp GOTMPDIR=$PWD/.audit/tmp GOPROXY=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local GOTELEMETRY=off`

1. `cat TASK.md && ls -laR . | head -100`
2. `cat -n run.go dag.go dispatch.go probe.go task_node.go`
3. `for f in log_writer.go func_writer.go color.go terminal.go server.go util/*.go verified/*/*.go proc/host.go proc/proc.go proc/noop.go proc/container.go; do echo; cat -n $f; done`
4. `for f in types/*.go; do echo; cat -n $f; done; head -30 ../go.mod; go version`
5. `cat -n proc/kubernetes.go`
6. `cat -n run.go | sed -n '64,390p'`
7. `cat -n run.go | sed -n '390,800p'; for f in dag.go dispatch.go probe.go task_node.go; do echo; cat -n $f; done`
8. `for f in env_vars.go envfile.go environ.go h*.go lifecycle.go metadata.go named_task.go port.go ports.go probe.go; do echo; cat -n $f; done` (in `types`)
9. `for f in spec.go strings.go task.go task_type.go tasks.go tcp*.go vol*.go work*.go; do echo; cat -n $f; done; head -12 ../../go.mod; go version; go env GOFLAGS GOPROXY GOCACHE`
10. `mkdir -p .audit/tmp .audit/gocache && date -u`; `cat > internal/audit_test.go`
11. `go vet ./internal/ && go test -race -timeout 120s ./internal/ 2>&1 | head -c 28000`
12. `sed -i 's/command: \[echo, x, y\], args: \[z\]/command: [echo, aa, bb], args: [cc]/' internal/audit_test.go`
13. `cat >` for `internal/audit_deadlock_test.go`, `internal/types/audit_test.go`, `internal/proc/audit_test.go`
14. `go vet ./internal/...`
15. `go test -race -timeout 120s ./internal/types ./internal/proc 2>&1 | head -c 14000`
16. `go test -race -v -timeout 120s -run 'Layered|SharedHook|Partial' ./internal/ 2>&1 | grep -v '^\s*\S*\[38' | head -c 5000`
17. `go test -timeout 120s -run 'Layered|ManyTasks' ./internal/ 2>&1 | head -c 2500; date -u`
18. `D=$(GOPROXY=off GOFLAGS=-mod=readonly go list -m -f '{{.Dir}}' github.com/fsnotify/fsnotify); grep -n "sendError\|Errors\|close(w" $D/backend_inotify.go | head -40; git status --short 2>/dev/null | head`
19. `cat >` for `internal/audit_stack_test.go`, `internal/proc/audit_group_test.go`, `internal/util/audit_test.go`
20. `go vet ./internal/... && go test -v -timeout 120s -run 'FanOut' ./internal/ 2>&1 | head -c 7000`
21. `go test -race -v -timeout 60s -run 'KilledAfter|Exclusive' ./internal/proc ./internal/util; nproc`
22. `go test -timeout 120s -count=3 -run 'SecondParent|SameName|SemaphoreWait|MutexWait|Blip|WithoutPorts|StalledWhile|StopsOnCancel|StaleProbe|AlwaysJob|DevNull|NeverRestart|Liveness' ./internal/ 2>&1 | grep -E ... | sed ... | sort | uniq -c`
23. `go test -timeout 120s -count=3 -run 'Watch|Lowercase|URLUses|LogTail|EventsMany|ClosesConn' ./internal/ 2>&1 | (same filter)`
24. `go test -timeout 120s -count=3 ./internal/proc 2>&1 | (same filter)`
25. `rm -rf /home/user/w-fd19f849/.audit; find . -newer TASK.md -type f; date -u`
26. `cat > REPORT.md` (this file), then the corrections and checks in the next line
27. `sed -i` on `REPORT.md` (the "Repeats" paragraph and the time used), `grep -n`/`tail` on `REPORT.md`, `ls -A`
