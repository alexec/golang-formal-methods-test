# Audit of `internal/`

Each test asserts the expected behaviour, so a **failing test demonstrates the defect**. No production file was changed. Tests:
`internal/audit_test.go`, `internal/proc/audit_test.go`, `internal/types/audit_test.go`.

- Platform: Go 1.27.5, linux/amd64.
- "Repeatable" means the test failed in every run made of it.
- Docker and Kubernetes findings used fake HTTP API servers, not a real daemon or cluster.
- `synctest` was used for the HTTP probe loop with a fake transport. It was not used for whole workflows, because real processes and fsnotify are not durably blocked in a bubble.

## Confirmed: high impact

### 1. Legacy task lists lose every task name
- **Where:** `types/task_type.go:16`, with `types/named_task.go:4` and `types/tasks.go:11-17`.
- **Input:** `{"spec":{"tasks":[{"name":"a","sh":"true"},{"name":"b","sh":"false"}]}}`
- **Expected:** tasks `a` and `b`. **Observed:** one task with the name `""`, holding the last entry.
- **Cause:** `NamedTask` embeds `Task`, so `(*Task).UnmarshalJSON` is promoted and `name` is never decoded.
- **Evidence:** `TestAuditLegacyTaskNames`, repeatable.

### 2. A file change while a task is blocked disables its watch
- **Where:** `run.go:361-363` and `:369-377` (flag set at `:165` and `:178`).
- **Schedule:** `child` watches `src` and depends on `parent` (`sleep 1`). Write `src` while `parent` runs, let `child` run, then write `src` again.
- **Expected:** a second run. **Observed:** the log says "src changed, re-running", but nothing runs.
- **Cause:** the blocked path does `continue` without clearing `changed`, and the later `childEvent` does not clear it either. The `CompareAndSwap(false, true)` then fails until some unblocked plain event (such as a restart) clears the flag.
- **Evidence:** `TestAuditWatchAfterBlockedEvent`, repeatable. `TestAuditWatchControl` (no write while blocked) passes.

### 3. A service that fails its liveness probe is never restarted
- **Where:** `run.go:477-482` and `:556-559`.
- **Input:** service with `livenessProbe` on a closed port, `failureThreshold: 1`, default policy `Always`.
- **Expected:** a restart (`types/task.go:47`: "it will be restarted if not"). **Observed:** `failed`, then `cancelled`; still one run after 8 s.
- **Cause:** the callback cancels the run's context, and the run treats any cancellation as a normal exit.
- **Evidence:** `TestAuditLivenessRestart`, repeatable. The readiness failure callback (`:490-493`) has the same code path; it was not tested separately.

### 4. A service with `restartPolicy: Never` or `OnFailure` is stopped as soon as it runs
- **Where:** `run.go:303-314` and `:317-322`.
- **Input:** `{type: Service, sh: "exec sleep 60", restartPolicy: Never}`
- **Expected:** kit keeps the service running. **Observed:** "exiting because all requested tasks completed", and the service is cancelled within milliseconds.
- **Evidence:** `TestAuditServiceNotAlwaysExits` (both policies), repeatable.

### 5. Cancelling a semaphore wait counts as a task failure
- **Where:** `run.go:466-469`.
- **Schedule A (shutdown):** two tasks share a one-seat semaphore; interrupt kit. **Expected:** nil, as for the other cancelled task. **Observed:** `failed tasks: [a]`. The graph `onFailure` hook is also selected from this result (`:269`, by reading).
- **Schedule B (file change):** a watched file changes while a job waits for the semaphore. **Expected:** the wait restarts. **Observed:** the main loop can read `failed` with policy `Never` and stop the whole workflow.
- **Evidence:** A: `TestAuditSemaphoreShutdown`, repeatable. B is a race: `TestAuditSemaphoreRerunStress` failed in 3 of 4 runs (27 of 40 workflows in the `-race` run). The single-workflow version, `TestAuditSemaphoreCancelledRerun`, passed every time.

### 6. Processes get no termination grace period
- **Where:** `proc/host.go:35`.
- **Input:** `trap 'touch graceful; exit 0' TERM; while :; do sleep 0.1; done`, grace period 3 s; cancel.
- **Expected:** the TERM handler runs. **Observed:** it does not.
- **Cause:** `exec.CommandContext` sends SIGKILL to the process on cancellation by default, at the same time as `stop` sends SIGTERM to the group.
- **Evidence:** `TestAuditGracefulStop`, repeatable.

### 7. Child processes outlive the run, and can outlive kit
- **Where:** `proc/host.go:56-62`.
- **Input:** a task whose background child ignores SIGTERM and redirects its output.
- **Expected:** the group is gone before `Run` returns. **Observed:** `Run` returns when the leader exits. The group SIGKILL comes from a goroutine that nobody waits for.
- **Effects:** `RunSubgraph` returns while the child is alive, and a watch re-run starts while the old child is alive. If kit exits within the grace period, the child is orphaned: two such children were still running after the test binary had exited.
- **Evidence:** `TestAuditOrphanAfterReturn`, `TestAuditRerunOverlap`, repeatable.

### 8. `log: /dev/null` makes any task that prints output fail
- **Where:** `run.go:542-544`.
- **Input:** `{sh: "echo hi", log: /dev/null}`. This value is documented at `types/task.go:41`.
- **Expected:** success. **Observed:** `failed: sync /dev/null: invalid argument`, and kit exits with an error.
- **Evidence:** `TestAuditDevNullLog`, repeatable.

### 9. A changed source in a watched directory does not cause a rebuild
- **Where:** `types/task.go:179-187`.
- **Input:** `watch: src`, `targets: out`; edit `src/main.go` in place so that it is newer than `out`.
- **Expected:** `Skip()` is false. **Observed:** true. Only the directory's own mtime is read, although the watcher walks the tree.
- **Evidence:** `TestAuditSkipNestedSource`, repeatable.

### 10. One failed readiness probe restarts all dependants
- **Where:** `probe.go:45-54` and `run.go:487-489`.
- **Schedule:** HTTP readiness returns 200, 200, 500, 200 with the default `failureThreshold` of 20.
- **Expected:** no transition, because the threshold was not reached. **Observed:** a second "ready" callback, which increases the gen, cancels the running child and starts it again.
- **Evidence:** `TestAuditProbeBlip` (synctest: 2 ready and 0 failure callbacks) and `TestAuditBlipRestartsChildren` (child started twice), repeatable.

### 11. A service that stalls while starting is treated as ready
- **Where:** `verified/phase/phase.go:10-11`, `task_node.go:57-68`, `run.go:303-306`.
- **Schedule:** `svc` never listens and has `stalledTimeout: 1s`; `job` takes 2 s; `child` depends on both.
- **Expected:** `child` stays blocked. **Observed:** `svc` becomes `stalled`, which does not block for a service, so `child` runs when `job` ends.
- **Evidence:** `TestAuditStalledStartingUnblocksChild`, repeatable. The completion check at `run.go:303` makes the same mistake (by reading).

### 12. A child with two parents runs twice when one parent has an `onSuccess` hook
- **Where:** `run.go:564-584`, with `:436`.
- **Schedule:** `a` succeeds and its hook takes 2 s; `b` succeeds during the hook; `child` depends on both.
- **Expected:** one run. **Observed:** two. If the first is still running, it is cancelled.
- **Cause:** `a` is already `succeeded`, so `child` is unblocked, but `a`'s gen increases only after the hook. The later event therefore looks fresh.
- **Evidence:** `TestAuditHookDuplicateChild`, repeatable. Without a hook, the same window exists but is very short.

### 13. A watched file is lost after an atomic save
- **Where:** `run.go:143-147` and `:159-182`.
- **Schedule:** `watch: src`; write `src.tmp`, rename it over `src`, then write `src` normally.
- **Expected:** at least one re-run. **Observed:** none, for the rename or the later write. The watch follows the old inode, and Remove/Rename events are ignored.
- **Evidence:** `TestAuditWatchAtomicSave`, repeatable.

### 14. A failed image build is ignored
- **Where:** `proc/container.go:94`.
- **Input:** the build response body is `{"error":"RUN false returned 1", ...}`. Docker reports build errors in the stream.
- **Expected:** `Run` returns an error. **Observed:** it returns nil after it creates and starts a container, so an old image with the same tag would be used.
- **Evidence:** `TestAuditBuildErrorIgnored` (fake daemon), repeatable. The pull path (`:141`) copies its stream in the same way; not tested.

### 15. Containers are reused after their inputs change
- **Where:** `proc/container.go:46-47` and `:78-79`.
- **Inputs:** (a) workflow-level `env` changes from `A=1` to `A=2`; (b) the Dockerfile changes.
- **Expected:** a new container (a) and a rebuild (b). **Observed:** "container already exists, skipping build/pull". The hash covers only the `Task`.
- **Evidence:** `TestAuditSpecEnvChangeReusesContainer`, `TestAuditDockerfileChangeNotRebuilt` (fake daemon), repeatable.

### 16. Cancelling during a Kubernetes delete hangs for ever
- **Where:** `proc/kubernetes.go:242-248`.
- **Schedule:** a changed object stays present after DELETE (for example, because of a finalizer); cancel.
- **Expected:** `Run` returns. **Observed:** still looping 5 s after the cancel. Only NotFound ends the loop, so a "context canceled" error never does. `RunSubgraph` waits for the task, so shutdown would hang too.
- **Evidence:** `TestAuditK8sDeleteWaitIgnoresCancel` (fake API server), repeatable.

## Confirmed: medium and low impact

| # | Where | Input or schedule | Expected | Observed | Test |
|---|---|---|---|---|---|
| 17 | `types/ports.go:36`, `run.go:331` | `ports: 8080` | Log shows `http://localhost:8080` | `http://localhost:0`: `HostPort` is unset and the log does not use `GetHostPort()` | `TestAuditPortURL` |
| 18 | `types/ports.go:36` | `ports: 70000` | Error | Accepted as port 4464 | `TestAuditPortsOverflow` |
| 19 | `types/ports.go:34-37` | `ports: null` (an empty YAML value) | No ports; task is a job | Port 0; task becomes a service | `TestAuditPortsNull` |
| 20 | `types/ports.go:54-55` | Two UI clients marshal a task with unsorted ports | Read-only | Data race, because the sort is in place under a read lock. It also changes `Ports[0]`, so the default readiness port went from 9000 to 8000 | `TestAuditDagRace` (needs `-race`), `TestAuditPortsMarshalRace` |
| 21 | `types/envfile.go:10` | `envfile: .env` | Accepted like other `Strings` fields | `cannot unmarshal string`: the defined type does not inherit `UnmarshalJSON` | `TestAuditEnvfileString` |
| 22 | `types/envfile.go:16` | Absolute `envfile` with `workingDir` set | File is read | Path becomes `<workingDir>/<absolute path>`; not found | `TestAuditAbsoluteEnvfile` |
| 23 | `types/strings.go:24-33` | `dependencies: null` | Empty list | Error about quotes, `EOF` | `TestAuditStringsNull` |
| 24 | `types/probe.go:84-87` | `?period=500ms` | 500 ms, or an error | 5 s | `TestAuditProbeSubSecond` |
| 25 | `types/probe.go:91-94` | `tcp://localhost:99999` | Error | Port 65535 | `TestAuditProbeBadPort` |
| 26 | `types/probe.go:72-76` | `http://localhost:80/h?check=db` | Query is kept | Query is dropped without an error | `TestAuditProbeQuery` |
| 27 | `probe.go:30` | HTTP server accepts but never answers | Probe fails | No failure after 1 h of fake time: no timeout | `TestAuditProbeHang` |
| 28 | `probe.go:26-57` | Cancel while a probe request is in flight | No callback | Callback still runs, and can change the status of a newer run | `TestAuditProbeCallbackAfterCancel` |
| 29 | `probe.go:27` | TCP probe, repeated | Connection closed | Never closed explicitly; 3 opened, 0 closed. Passed 1 of 4 runs, probably because the garbage collector closed them | `TestAuditTCPProbeLeak` |
| 30 | `probe.go:42` | `livenessProbe: {initialDelaySeconds: 1}` | Validation error | Whole process panics: "probe not supported" | `TestAuditCrashEmptyProbe` |
| 31 | `server.go:171-173` | UI port already in use | Error from `RunSubgraph` | Whole process panics, and the running task's process was left behind | `TestAuditCrashPortInUse` |
| 32 | `server.go:72-77` | 101 tasks, GET `/events` | Event stream | Handler blocks for ever on its 100-slot channel. 100 tasks work | `TestAuditEvents101` |
| 33 | `server.go:119-148`, `run.go:520` | Task re-runs while its log is open in the UI | New output is shown | `os.Create` truncates the file but the reader keeps its old offset, so output is lost until the file grows past it | `TestAuditLogTailTruncate` |
| 34 | `server.go:120-134` | A log line over 64 KiB | Stream continues | Stream ends | `TestAuditLogTailLongLine` |
| 35 | `run.go:117-160` | One task has a missing `watch` path | Error, no residue | The error is returned, but watcher goroutines spin on closed channels: 335 CPU ticks in 1 idle second with 31 tasks. Matters only if the caller continues without cancelling | `TestAuditWatcherSpinAfterSetupError` |
| 36 | `run.go:520-524` | `restartPolicy: Always`, log directory missing at first and created later | Retry | `failed` for ever, no restart. A service without ports is also shown as running, and its children queued, before the log file is opened | `TestAuditLogDirFailureNoRestart` |
| 37 | `run.go:309-313` | Request `svc` and skip `svc` | Exit, nothing to run | Runs until interrupted, because the default service policy is `Always` | `TestAuditSkippedServiceNeverExits` |
| 38 | `run.go:457`, `:502-503` | `src` changes while a no-port service waits for a mutex | The superseded run stops | It takes the mutex, reports `running` and queues its children; the child was then cancelled and started again. Timing-dependent: the test failed in 1 of 7 runs | `TestAuditCancelledMutexWaiterQueuesChildren` |
| 39 | `proc/container.go:206` | `tty: true` | Output is shown | All output lost: `Unrecognized input header: 104`. TTY logs are not multiplexed | `TestAuditTTYLogs` |
| 40 | `proc/container.go:97` | `imagePullPolicy: IfNotPresent` | Look for a local image first | Always pulls | `TestAuditIfNotPresentPulls` |
| 41 | `proc/kubernetes.go:188-192` | Deployment with only `matchExpressions` | Applied, or an error | Panic: assignment to entry in nil map. The template-label code at `:199-203` has the same pattern (by reading) | `TestAuditK8sNoMatchLabels` |
| 42 | `proc/kubernetes.go:139-155` | Manifest with a comment-only document before `---` | Document is ignored | `groupVersion shouldn't be empty`; the task fails | `TestAuditK8sEmptyDoc` |
| 43 | `proc/kubernetes.go:131-151` | ConfigMap in `a.yaml`, its Namespace in `b.yaml` | Namespace is created first, as `:408` intends | ConfigMap is created first: sorting is per file. A real cluster should reject this | `TestAuditK8sNamespaceAcrossFiles` |

Rows without a frequency note were repeatable.

## Hypotheses (not confirmed by a test)

- `server.go:160`: `wg.Add(1)` runs in the server goroutine, so it can race with `wg.Wait()` if kit is cancelled at once. `TestAuditServerRace` did not show this.
- `server.go:164`: `Shutdown` receives an already cancelled context, so it cannot wait for connections. The tests did log "context canceled" at each stop.
- `run.go:159`: `watcher.Errors` is never read. An inotify queue overflow could block fsnotify and stop the watch.
- `run.go:170-174`: only the top directory of a newly created tree is added to the watcher.
- `run.go:459` and `:471`: the task's mutex and semaphore are held during its lifecycle hook, so a long hook delays other users. This may be intended.
- `proc/host.go:75-76`: SIGKILL goes to the group ID after the grace period even if the group has ended, so a reused ID could be hit.
- `proc/host.go:35`: `append(command[1:], h.Args...)` can write to shared spare capacity when a hook task runs more than once at the same time.
- `proc/container.go:187-195`: if the context is cancelled during `ContainerStart`, the daemon may start the container but no stop is registered.
- `proc/kubernetes.go:186`: DaemonSet, Job and ReplicaSet pod templates do not get the label, so their pods get no logs or port forwarding.
- `proc/kubernetes.go:306-310` and `:346-350`: `Load` then `Store` is not atomic, so two log tails or forwards can start for one key.
- `types/task.go:153`: for a container task, `workingDir` is a path in the container but is also used to find `envfile` on the host.

## Checked without a finding

- Cycle detection and `Subgraph` (by reading).
- A last output line without a newline is kept (`TestAuditNoTrailingNewline`).
- A UI-enabled workflow polled under `-race` (`TestAuditServerRace`).

## Limits

- `ps`, used to find leftover test processes, listed processes of the whole machine. Its output included the command line of another session's audit, with test source for the same project. That is information from outside this directory. It arrived after all tests here had been written, and no finding was added or changed because of it.
- Some early command output was saved automatically by the tool outside this directory. Those files were not opened; the sources were read again in smaller parts.
- Four leftover test processes were stopped, after their working directories showed that they came from this audit.

## Commands run

`$W` is `/home/user/w-0255bc21`. The Go commands ran after `. .audit/env.sh`, which set `GOCACHE`, `TMPDIR` and `GOTMPDIR` inside `$W/.audit`, `GOPROXY=off`, `GOFLAGS=-mod=readonly` and `GOTOOLCHAIN=local`.

```
cat TASK.md; ls -laR . | head -80
cat -n run.go task_node.go dag.go
for f in dispatch.go func_writer.go log_writer.go probe.go server.go terminal.go color.go util/*.go proc/host.go proc/proc.go proc/noop.go proc/container.go; do cat -n $f; done
for f in types/*.go; do cat -n $f; done; ls -R verified; cat ../go.mod | head -50
cat -n proc/kubernetes.go; for f in $(find verified -name '*.go'); do cat -n $f; done; go version
(the sources again in five smaller parts with cat -n); head -30 ../../go.mod; grep -n "EventSource\|phase" ../index.html | head -40
mkdir -p .audit/tmp .audit/cache; cat > .audit/env.sh; cat > internal/types/audit_test.go; cat > internal/audit_test.go
gofmt -l internal
go test -timeout 120s ./internal/types/ -run Audit
go test -race -timeout 120s ./internal/types/ -run 'AuditPortsMarshalRace'
go test -race -timeout 120s ./internal/ -run Audit -v > .audit/int.log; grep -nE ... .audit/int.log
sed -n 1,277p .audit/int.log | cut -c1-220
python3 - (edit internal/audit_test.go); gofmt -w internal/audit_test.go internal/types/audit_test.go; cat > internal/proc/audit_test.go
go test -timeout 100s ./internal/proc/ -run Audit -v > .audit/proc.log; cut -c1-500 .audit/proc.log
go test -race -timeout 120s ./internal/ -run 'Probe|Blip|Events|DagRace|LogTail|Crash|Spin|Stress|ServerRace|Overlap' -v > .audit/int2.log; grep -nE ... .audit/int2.log
sed -i (namespace name in internal/proc/audit_test.go); cat >> internal/proc/audit_test.go; cat >> internal/audit_test.go
go test -timeout 60s ./internal/proc/ -run 'AcrossFiles|IfNotPresent' -v
go test -race -timeout 60s ./internal/ -run 'SkippedService|MutexWaiter' -v
sed -n ... .audit/int2.log
go vet ./internal/...; go build ./internal/...
for i in 1 2 3; do go test -count=1 -timeout 120s ./internal/ -v; done
ps -eo pid,ppid,args | grep -E 'sleep|trap' | grep -v grep; ls internal; grep -n "Fatal\|connections" .audit/int2.log
readlink /proc/<pid>/cwd (4 leftover processes); kill -9 <pid> (the same 4)
go test -count=1 -timeout 60s ./internal/proc/ ./internal/types/
go test -race -count=3 -timeout 60s ./internal/ -run 'MutexWaiter|DagRace'
date -u
cat > REPORT.md; gofmt -l internal/audit_test.go internal/proc/audit_test.go internal/types/audit_test.go
chmod -R u+w .audit; rm -r .audit; find . -newer TASK.md -type f; tail -3 REPORT.md
```
