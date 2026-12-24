# Audit of the workflow engine under `internal/`

Method: code reading, then one test per suspicion. Go 1.27.5, `-race`, `testing/synctest` for probe timing,
in-process fake Docker and Kubernetes APIs for `proc`. No production file was changed.

Tests are in `internal/audit_test.go`, `internal/proc/audit_test.go` and `internal/types/audit_test.go`.
**Each test asserts the expected behaviour, so a FAIL is the evidence.** In the final run 3 baseline tests
passed (`TestBaselineChain`, `TestContainerBaseline`, `TestK8sBaseline`) and the other 53 failed.
The six main scheduling/process tests were repeated: five failed every time (5/5 in the last repeat); #6b
is a race and failed 3/5.

"Expected" comes from code comments, field documentation or ordinary semantics. Where that is a matter of
opinion the finding is in section C. Real Docker, Kubernetes and the `kit` main program were not run.

## A. Confirmed, high impact

### 1. A declared dependency is dropped when another path implies it
`run.go:87-92`, `dag.go:80-87`
- Input: service `a`; job `b` (deps `[a]`, 1.2 s); `c` (deps `[a, b]`). `a` exits 1 after 0.5 s.
- Expected: `c` waits until `a` is running again. `run.go:350` says all parents must be ready.
- Observed: `c` starts while `a` is `failed`. The edge a->c was removed, so only `b` is checked. The
  reduction is valid for start order, but not for a service that can go down again later.
- Evidence: `TestReducedEdgeIgnoresFailedService`; trace `a-up, a-down, b-done, c-start`.

### 2. `stalledFrom` is not cleared by a status change, so later output restores an old phase
`task_node.go:44-49` (setStatus), `66-75` (unstall); caller `run.go:524`
- Input A: job `sleep 0.6`, `stalledTimeout: 200ms`, with an `onSuccess` hook that prints; `b` depends on it.
  Schedule: running -> stalled -> succeeded -> hook output -> `unstall` -> **running**.
- Expected: the job stays `succeeded` and `b` runs. Observed: `b` is "blocked by a (running)" and the
  workflow never ends.
- Input B: starting -> stalled -> ready (`running`) -> first output -> **starting**. A ready service blocks
  its dependents again.
- Evidence: `TestStalledJobWithHookNeverFinishes` (A, end to end); `TestStalledFromIsStale` (A and B, unit).

### 3. A task and its hook with the same mutex deadlock
`run.go:448-452` (held until the goroutine returns), `561`, `601-605`
- Input: `a: {mutex: m, lifecycle: {onSuccess: hook}}`, `hook: {mutex: m}`.
- Expected: hook runs, kit exits. Observed: the hook waits for the mutex that its own caller holds. Cancel
  does not help, because `mu.Lock()` ignores the context; shutdown hangs in `wg.Wait()`.
- Evidence: `TestHookWithSameMutexDeadlocks`; not finished 3 s after cancel, hook never ran.

### 4. A probe failure stops the task and never restarts it
`run.go:470-475`, `479-487`, `549-552`
- Input: service `sleep 30` with a liveness probe on a closed port, `failureThreshold: 1`.
- Expected: restart (`types/probe.go:11`, `types/task.go:47`: "it will be restarted if not").
- Observed: failed -> `cancel()` -> the run sees its context cancelled -> `cancelled` -> return, before the
  restart code. The service stays down and kit keeps running. A readiness failure takes the same path (read,
  not tested).
- Evidence: `TestLivenessFailureRestarts`; 1 start in 6.5 s (restart delay is 3 s).

### 5. Processes get SIGKILL at once; the termination grace period has no effect on the main process
`proc/host.go:35` (with `56-61`)
- Input: `trap 'sleep 0.2; echo graceful' TERM` in a service; cancel. Default grace 3 s.
- Expected: SIGTERM, then SIGKILL after the grace period. Observed: `exec.CommandContext` kills the leader
  as soon as the context ends, in parallel with `stop`'s SIGTERM. The handler never completes. This affects
  each shutdown, each watch re-run and each hook that is interrupted.
- Evidence: `TestGracefulTermination`; failed 20/20.

### 5b. Run does not wait for the process group, so children can outlive kit
`proc/host.go:56-62`
- Input: a group member that ignores SIGTERM and has its output redirected.
- Expected: the group is gone when the run ends. Observed: `Run` returns when the leader dies, while the
  goroutine that must send the group SIGKILL still sleeps for the grace period. If kit exits then, the
  SIGKILL is never sent. On a re-run, old children can overlap the new instance.
- Evidence: `TestSurvivorAfterShutdown`; member alive after `RunSubgraph` returned. That the orphan survives
  the exit of the real binary is inferred.

### 6. Cancel while waiting for a semaphore is recorded as a failure
`run.go:459-462`
- 6a input: `a` and `b` share a semaphore of 1; interrupt while `b` waits. Expected: `cancelled`, nil error.
  Observed: `failed tasks: [b]` and the graph `onFailure` hook runs.
  Evidence: `TestSemaphoreWaitCancelledIsNotFailure`.
- 6b input: `b` waits and one of its watched files changes. Expected: `b` queues again. Observed: the old run
  sets `failed`; if the main loop sees this before the new run sets `waiting`, kit stops the whole workflow
  ("exiting because task b failed"). Evidence: `TestSemaphoreWaitRerunKillsGraph`; race, 3 of 5 runs.

### 7. `log: /dev/null` makes the task fail
`run.go:535`
- Input: `{sh: "echo hi", log: /dev/null}`, a value that `types/task.go:41` documents.
- Expected: success. Observed: `failed: sync /dev/null: invalid argument`, and kit exits. `fsync` is not
  supported there; the same applies to a pipe or terminal such as `/dev/stdout` (inferred).
- Evidence: `TestDevNullLog`.

### 8. One failed readiness check restarts all dependents
`probe.go:45-57`, `run.go:480-482`, `429`
- Input: service probe OK, one 503, OK; `failureThreshold: 20`.
- Expected: no effect below the threshold. Observed: one failure resets `successes`, the next success equals
  the threshold again, `queueChildren` raises `gen`, and the running child is cancelled and started again.
- Evidence: `TestReadinessBlipRestartsChildren` (2 starts); `TestProbeBlip` (synctest, 2 callbacks).

### 9. A child runs twice if a parent has a hook
`run.go:557-573`; `gen` is raised at `429`, after the phase is already `succeeded`
- Input: `a` (instant, `onSuccess` hook of 1.5 s), `b` (0.5 s), `c` (deps `[a, b]`, 2 s).
- Expected: `c` runs once. Observed: at 0.5 s `b` starts `c`, as `a` is `succeeded` but its gen is still old.
  At 1.5 s `a` raises gen, so `c` is cancelled half-way and started again.
- The same window, but very short, exists between `setNodeStatus` and `queueChildren` for skipped tasks (not tested).
- Evidence: `TestDiamondWithHookRunsChildTwice`; trace `c-start, c-start, c-end`.

### 10. A service with a readiness probe but no `ports` counts as ready at once
`run.go:491-497`
- Input: service with `readinessProbe` (2 s delay), no `ports`; `b` depends on it.
- Expected: `b` starts after the probe succeeds. Observed: `running, no ports to expose` at once, `b` starts
  before any probe, then the probe success cancels and restarts `b`.
- Evidence: `TestReadinessProbeWithoutPorts`; 2 starts, the first before the first probe.

### 11. Shutdown hangs while a Kubernetes object is being deleted
`proc/kubernetes.go:242-248`
- Input: changed manifest; the old object does not go away (finalizer); cancel.
- Expected: `Run` returns. Observed: the loop leaves only on NotFound. A cancelled context, or any other
  permanent error, loops for ever.
- Evidence: `TestK8sDeleteWaitIgnoresCancel`; not returned 8 s after cancel.

### 12. A failed image build is ignored
`proc/container.go:88-96`
- Input: build response stream with `{"error":"RUN failed"}`. Docker reports build errors in the stream.
- Expected: task fails. Observed: the stream is only copied to stdout; kit then creates and starts the
  container, so an old image with that tag is used without notice. `ImagePull` (`135-143`) has the same
  pattern (read, not tested).
- Evidence: `TestContainerBuildError`; calls `/build`, `/containers/create`, `/start`, nil error.

## B. Confirmed, medium or low impact

| # | Location | Input | Expected | Observed | Test |
|---|---|---|---|---|---|
| 13 | `run.go:570-573` | job `a` with `restartPolicy: Always`, `b` depends on `a` | `b` is queued when `a` succeeds | queued after the 3 s restart delay, and after `a`'s own restart event, so it also races with the re-run of `a` | `TestAlwaysJobChild` |
| 14 | `run.go:589-606` | hook with `semaphore: s` (1 seat), `b` holds `s` | hook waits, as it does for a mutex | hook runs inside `b`'s section | `TestHookIgnoresSemaphore` |
| 15 | `run.go:164-181` | watched file replaced by rename (many editors save so) | re-run | no re-run, and the watch is lost: later writes are missed too | `TestWatchAtomicReplace` |
| 16 | `run.go:164-181` | file deleted in a watched directory | re-run | nothing | `TestWatchDelete` |
| 17 | `run.go:172-180` | `mkdir d/new`, then another event within 100 ms | `d/new` is watched | the debounce drops the callback that adds the watch | `TestWatchNewDirectoryDebounced` |
| 18 | `run.go:175-176` | `mkdir -p d/x/y`, later write `d/x/y/f` | re-run | the new tree is not walked; `y` is not watched | `TestWatchNestedNewDirectory` |
| 19 | `run.go:75,117-151` | `watch: ["."]`, task prints a line | 1 run | kit's own `logs/*.log` triggers the watch: 19 runs in 2 s | `TestWatchDotLoops` |
| 20 | `run.go:330` | `ports: 8080` (integer form) | `http://localhost:8080` | `http://localhost:0`; uses `HostPort`, not `GetHostPort()` | `TestPrintedPort` |
| 21 | `probe.go:30` | server accepts but never replies | probe failure | no timeout; no failure after 1 h of virtual time | `TestProbeHang` |
| 22 | `probe.go:45-57` | run cancelled while a check is in flight | no callback | callback runs; at `run.go:470-486` it writes the old run's result to the shared node (effect on a new run is inferred) | `TestProbeCallbackAfterCancel` |
| 23 | `probe.go:27` | TCP probe succeeds | connection closed | never closed; one fd per period until GC (10 -> 68 fds) | `TestTCPProbeLeaksConnections` |
| 24 | `probe.go:42`, `types/task.go:17` | `readinessProbe: {periodSeconds: 1}` | validation error | passes `Validate`, then panics in a goroutine, which crashes kit | `TestEmptyProbePanics`, `TestEmptyProbeValidated` |
| 25 | `proc/host.go:35` | one hook `{command: [echo, a, b], args: [c]}` used by 3 tasks | no shared writes | `append(command[1:], ...)` writes to the shared array: `-race` report. Values are equal, so no wrong output seen | `TestSharedHookRace` |
| 26 | `proc/container.go:206` | `tty: true` | output shown | `Unrecognized input header`, output lost; a TTY stream is not multiplexed | `TestContainerTTYOutput` |
| 27 | `proc/container.go:46` | workflow-level `env` changes A=1 to A=2 | container recreated | hash covers only the task; the old container with A=1 is reused | `TestContainerSpecEnvChange` |
| 28 | `proc/kubernetes.go:139-155` | empty or comment-only YAML document | skipped | task fails: `groupVersion shouldn't be empty` | `TestK8sEmptyDocument` |
| 29 | `proc/kubernetes.go:139` | separator `--- # comment` | 2 objects | the second object is dropped with no error | `TestK8sSeparatorVariants` |
| 30 | `proc/kubernetes.go:188-192` | Deployment with only `matchExpressions` | applied | panic: assignment to entry in nil map (199-203 has the same form) | `TestK8sDeploymentMatchExpressions` |
| 31 | `types/ports.go:31-33` | `ports: 70000` | error | accepted as 4464 | `TestPortOutOfRange` |
| 32 | `types/ports.go:31-33` | `ports:` (null) | no ports | port 0; the job becomes a service | `TestPortsNull` |
| 33 | `types/port.go:31-34` | `ports: [8080]` | accepted, as `ports: 8080` is | unmarshal error | `TestPortsIntList` |
| 34 | `types/strings.go:28-33` | `args:` (null) or `args: ""` | empty list | error `EOF` | `TestStringsNull`, `TestStringsEmpty` |
| 35 | `types/strings.go:30` | multi-line string `a b` / `c d` | 4 items, or an error | only the first line is read; the rest is dropped with no error | `TestStringsMultiline` |
| 36 | `types/strings.go:28-30` | `command: "echo  hi"` (two spaces) | 2 items | 3 items, one empty | `TestStringsDoubleSpace` |
| 37 | `types/probe.go:84-87` | `?period=500ms&initialDelay=100ms` | about 500 ms / 100 ms, or an error | truncated to 0, so both become the 5 s default | `TestProbeSubSecond` |
| 38 | `types/probe.go:72-76` | `http://localhost:80/h?check=db` | query kept | query dropped | `TestProbeQuery` |
| 39 | `types/http_get_action.go:44` | `httpGet: {port: 8080, path: health}` | `/health` | `http://localhost:8080health`, never valid | `TestProbePathNoSlash` |
| 40 | `types/envfile.go:16` | absolute `envfile` with `workingDir` | absolute path used | joined to `workingDir`, file not found. `watch` (`run.go:125`) and `targets` (`task.go:198,209`) join in the same way (read) | `TestEnvfileAbsolute` |
| 41 | `server.go:72-78` | UI with 101 or more tasks | event stream | the handler fills a 100-slot channel before it has a reader, and blocks for ever | `TestEventsMoreThan100Tasks` |

## C. Behaviour confirmed, but the intent is unclear

- **Service with `restartPolicy: Never` (or `OnFailure`) is killed as soon as it runs.** `run.go:302-321`: a
  running service counts as complete, so kit exits and cancels it. Observed after about 1 ms.
  `TestServiceNeverRestartIsKilled`. The comment "Services are complete when running" may mean this is wanted.
- **`type: service` in lower case is accepted but is not a service.** `types/task_type.go:6-7`,
  `types/task.go:37,222`. The field comment documents lower case; the constants are `Service` and `Job`, and
  `Validate` does not check. The task gets restart policy `Never`. `TestLowercaseServiceType`.
- **`envfile: .env` is rejected.** `types/envfile.go:10`: `type Envfile Strings` does not inherit
  `UnmarshalJSON`, so only the list form works. `TestEnvfileString`.
- **Container `workingDir` is used as a host path** for `watch` (`run.go:125`), so `workingDir: /app, watch: [src]`
  stops with `failed to stat "src"`. `TestContainerWorkingDirWatch`. `envfile` and `targets` join in the same way (read).
- **`watch: ["."]` with `targets: [out]` is never skipped**, as the target is also counted as a source.
  `types/task.go:172-219`, `TestSkip`. The same test logs that a target directory counts as up to date if any
  one file in it is new, even if another file is older than the source.
- **A process that leaves a background child with its stdout keeps the task running** until the child exits.
  `proc/host.go:62`, no `WaitDelay`. `TestHostBackgroundChild` (`sleep 3 & exit 0` takes 3 s). Usual Go behaviour.

## D. Hypotheses, from reading only (not tested)

- `run.go:448-450`: `mu.Lock()` for a task mutex ignores the context, so a cancelled run stays queued and can
  still pass through "running" and queue its children after it gets the lock.
- `run.go:503-511`: the task mutex and semaphore stay held during the 3 s restart delay.
- `run.go:162`: `watcher.Errors` is never read; an inotify overflow could block the watcher.
- `run.go:397`: after `RunSubgraph` returns nothing reads `events`, so late goroutines can leak. This matters
  only if the process lives on.
- `server.go:171-173`: a UI port that is in use panics and so skips the shutdown of running tasks.
- `server.go:160`: `wg.Add` runs in a goroutine and can race with `wg.Wait` on a very early cancel.
- `server.go:164`: `Shutdown` gets a context that is already cancelled, so it is not graceful.
- `server.go:119-148`: log tailing does not notice that a re-run truncated the file, and can split a partial line.
- `proc/container.go:62`: the error from the first `getContainer` is overwritten and lost.
- `proc/container.go:97`: `imagePullPolicy: IfNotPresent` always pulls.
- `proc/kubernetes.go:186`: DaemonSet and Job pod templates do not get the label, so their pods get no logs or
  port-forwarding.
- `proc/kubernetes.go:306-310, 346-350`: `Load` then `Store` is not atomic; quick pod updates could start two tails.
- `types/task.go:57` says a manifest task waits until resources are ready; no code does that.

## Commands run

All in `/home/user/w-ca39cd8d`. Go commands used `TMPDIR=.tmp GOCACHE=.gocache` (absolute paths inside this
directory) and `GOPROXY=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local`, set by `. .tmp/env.sh`.

```
cat TASK.md; ls -laR . | head -80
ls -laR internal/verified; go version; head -20 go.mod; cat -n internal/run.go
cat -n <each .go file in internal, internal/util, internal/types, internal/proc, internal/verified>   (shell for loops)
mkdir -p .tmp .gocache
cat > internal/audit_test.go; cat > internal/types/audit_test.go; cat > .tmp/env.sh
go vet ./internal/... | tail -20
go test -timeout 120s ./internal/types | tail -60
go test -c -race -o .tmp/i.test ./internal
../.tmp/i.test -test.timeout 120s -test.v > ../.tmp/i.log      (in internal/; aborted by a synctest leak in my own test, fixed)
grep / wc / head / sed / cut on .tmp/i.log
python3 (edit internal/audit_test.go)
go test -c -race -o .tmp/i.test ./internal
../.tmp/i.test -test.timeout 120s -test.v -test.run 'Probe|Blip|Events'      (in internal/)
cat > internal/proc/audit_test.go; sed -i (edits to my test files); cat >> internal/audit_test.go
go test -race -timeout 120s -v ./internal/proc
gofmt -l internal
go test -race -timeout 120s -run 'Blip$|Leaks|EmptyProbe' ./internal
gofmt -w internal/audit_test.go internal/proc/audit_test.go internal/types/audit_test.go
go test -race -count=1 -timeout 120s ./internal/... > .tmp/final.log; grep on .tmp/final.log
grep -n '^func Test' <the three test files> | wc -l
go test -race -count=5 -timeout 120s -run 'ReducedEdge|StalledJob|SameMutex|Diamond|Graceful|Rerun' ./internal | grep -c '^--- FAIL'
find . -newer TASK.md -type f -not -path './.gocache/*' -not -path './.tmp/*'
go test -race -count=5 -timeout 120s -v -run 'ReducedEdge|StalledJob|SameMutex|Diamond|Graceful|Rerun' ./internal | grep | awk | sort | uniq -c
go test -count=20 -timeout 120s -v -run 'Graceful' ./internal | grep | awk | sort | uniq -c
ls logs internal/logs
cat > REPORT.md
rm -rf .tmp .gocache; ls -la
```
