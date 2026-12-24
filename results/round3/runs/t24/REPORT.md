# Audit of the workflow engine under `internal/`

Method: code reading, then Go tests with real processes, fake Docker and Kubernetes HTTP servers, `-race`, and
`testing/synctest` (one test, B17). No production file was changed. Tests added:
`internal/audit_test.go`, `internal/audit2_test.go`, `internal/audit3_test.go`, `internal/proc/audit_test.go`,
`internal/types/audit_test.go`. All test names below start with `TestAudit_`. **A failing audit test means the
defect is present**; the suite is expected to be red. Raw output of the main runs is in `audit-evidence/`; output of the `internal/types`, `audit3_test.go` and `PortInUsePanics` runs was not saved, only quoted here.

"Confirmed" means observed in a run. Where the *intended* behaviour is my inference and not stated in the code, the
entry says so. Docker and Kubernetes findings were observed against fakes, not a real daemon or cluster.

## Confirmed: high severity

### A1. Tasks that share an envfile get each other's environment
- **Where:** `internal/types/envfile.go:52,67-68` (cached slice returned without a copy); appended to at
  `types/spec.go:39`, `types/task.go:158`, `types/environ.go:17`.
- **Input:** workflow `envfile` with 3 lines (`X=1 Y=2 Z=3`, so the slice has len 3, cap 4), and tasks each with `env: {NAME: <own name>}`.
- **Expected:** each task sees its own `NAME`. **Observed:** `append` writes into the cached backing array, so the last writer wins.
- **Evidence:** `EnvfileAliasSequential`, `EnvfileAliasSpec`: a's slice changes from `NAME=a` to `NAME=b` with no concurrency.
  `EnvfileAcrossTasks`: 16 tasks through `RunSubgraph`, real processes report `t13 got t1`, `t11 got t1`, ...
  `-race`: DATA RACE, read `proc/host.go:40`, write `types/environ.go:17`. This can hand one task's secrets to another.
- It depends on spare capacity: 3, 5, 6 or 7 lines are affected; 1, 2 or 4 are not.

### A2. After the main process exits, cancel no longer stops its process group; shutdown hangs
- **Where:** `internal/proc/host.go:43-53`. `exec.Cmd` stops watching the context once the leader exits, so `cmd.Cancel`
  never runs, while `cmd.Wait` still waits for the output pipe held by a background child (no `WaitDelay`).
- **Input:** `sh: "sleep 14 & echo started"`, cancel after 1 s, grace period 0.
- **Expected:** the group is killed and kit returns. **Observed:** kit had not returned 8 s after cancel.
- **Evidence:** `BackgroundChildBlocksShutdown` (stuck). The control `BackgroundChildControl` (same command plus `; wait`) stops in 1 ms.
  A never-ending child hangs shutdown for ever, and also blocks a re-run, which needs `node.mu`.

### A3. A liveness or readiness failure stops the task for good, and the failure is lost
- **Where:** `internal/run.go:473-478,486-489` with `run.go:552-555`. The probe calls `cancel()`, so the run ends as
  "cancelled" and returns before the restart and hook code.
- **Expected:** `types/task.go:47` says "it will be restarted if not" alive. Failure should also run `onFailure` and give an error.
- **Observed** (`LivenessFailure`; closed port, period 1 s, failureThreshold 1):
  - `restartPolicy: Always`: 1 start in 10 s, never restarted, hook not run, kit keeps running with a dead service.
  - `restartPolicy: Never`: kit exits because of the failure, but `RunSubgraph` returns **nil** and `onFailure` does not run.
- The readiness branch has the same code; only liveness was run.

### A4. A service with a readiness probe but no `ports` is "running" at once
- **Where:** `internal/run.go:495` tests `t.Ports != nil` and not whether there is a readiness probe.
- **Input:** `svc: {sh: "exec sleep 60", readinessProbe: tcp on a closed port}`, `child` depends on `svc`.
- **Expected:** child waits for readiness. **Observed:** child ran and kit exited with success after 4 ms (`ReadinessWithoutPorts`).

### A5. A service that stalls while starting counts as ready
- **Where:** `internal/verified/phase/phase.go:10-11`, `run.go:305-308`, `task_node.go:53-63`. "stalled" hides whether the
  task was "starting" or "running".
- **Schedule:** `svc` has a port that never opens and is silent for `stalledTimeout` (200 ms in the test, default 30 s);
  `child` depends on `svc` and on `job`; `job` ends after the stall.
- **Expected:** child stays blocked. **Observed:** child ran, and kit logged "all requested tasks are running" (`StalledWhileStartingUnblocks`).

### A6. A lifecycle hook is killed on its second write
- **Where:** `internal/run.go:563-567` starts the hook asynchronously with `out`; `defer file.Close()` (`run.go:521`) closes that log file when the task goroutine returns.
- **Input:** `a` has `onSuccess: hook`; hook is `sleep 0.3; echo one; sleep 0.3; echo two; sleep 0.3; touch hookdone`.
- **Expected:** the hook completes. **Observed:** `lifecycle hook failed: signal: broken pipe`; `hookdone` is not created (`HookOutputAfterLogClosed`).
  The first write to the closed file ends the copy goroutine. Also applies to `onFailure` with policy Never (same path, not run).

### A7. Re-triggering a task that waits for a semaphore can end the whole workflow
- **Where:** `internal/run.go:462-465` sets "failed" when `Acquire` is only cancelled; `run.go:294-297` exits on it.
- **Schedule:** `holder` has the only seat, `b` waits, `b`'s watched file changes. The old run of `b` sets "failed"; before the new run
  sets "waiting", the main loop handles any poison pill.
- **Expected:** `b` waits again. **Observed:** `exiting because task "b" failed`, error `failed tasks: [b]`, holder killed.
- **Evidence:** `SemaphoreRetriggerBusy` 8/8 with 20 other tasks watching the same file and a log sink taking 1 ms per write. In a quiet
  workflow the window is small: `SemaphoreCancel` and `SemaphoreRetrigger` did not hit it.
- **Deterministic variant:** a plain interrupt while `b` waits returns `failed tasks: [b]`, not nil (`SemaphoreShutdown`).

### A8. A child with two parents can start twice for the same parent runs
- **Where:** `internal/run.go:560` sets "succeeded", but the gen is incremented later, at `run.go:432` through `:579`. Same gap for "skipped" (`:444-445`) and readiness (`:484-485`).
- **Schedule:** p0 has queued c; p1 is "succeeded" but has not called `nextGen`; the main loop starts c with gens {p0:1, p1:0};
  p1 increments its gen and queues c; `fresh` is true, so the first run of c is cancelled and c starts again.
- **Expected:** one run (the purpose of `dispatch.go:12-15`). **Observed:** started, killed, started again.
- **Evidence:** `DiamondDoubleRunSlowLog` 40/40 with a log sink taking 1 ms per write. With an in-memory sink, 0/40 (`DiamondDoubleRun`), so it needs a slow log or an unlucky schedule.

### A9. Skip ignores changed files inside a watched directory
- **Where:** `internal/types/task.go:179-187` takes the mtime of the directory only, while `run.go:132-147` watches it recursively.
- **Input:** `watch: src`, `targets: out`; mtimes: `src` -3 h, `out` -2 h, `src/a.go` -1 h.
- **Expected:** run. **Observed:** `Skip()` is true (`SkipIgnoresFilesInWatchedDir`). Editing a source in place triggers a re-run that is then skipped.

### A10. An old container run stops the new one
- **Where:** `internal/proc/container.go:190-195`. The stop goroutine is not awaited, starts on every `cancel()` (also after a normal exit), and finds the container by name.
- **Schedule:** run 1 exits, `restart()` cancels its context, run 2 starts the same container, then run 1's stop arrives.
- **Observed:** calls `pull create start create:conflict start stop(running=true)`; a 3 s second run ended after 0.1 s
  (`ContainerStopFromOldRunHitsNewRun`, fake daemon with a 100 ms delay on stop).

### A11. Waiting for a Kubernetes delete ignores cancel
- **Where:** `internal/proc/kubernetes.go:242-248` leaves the loop only on NotFound; every other error, including a cancelled context, loops.
- **Input:** a changed manifest whose existing object has a finalizer; cancel during the wait.
- **Expected:** `Run` returns. **Observed:** still looping 6 s after cancel (`K8sDeleteWaitIgnoresCancel`), so kit's shutdown waits for ever.

## Confirmed: medium severity

### B1. A UI port in use crashes kit
`internal/server.go:171-173` panics in a goroutine. Input: `port` already bound. Expected: an error from `RunSubgraph`.
Observed: `panic: listen tcp 127.0.0.1:...: bind: address already in use` (`PortInUsePanics`, needs `AUDIT_CHILD=1`).
Tasks run in their own process groups, so no cleanup stops them.

### B2. A service with `restartPolicy: Never` is killed as soon as it is running
`internal/run.go:305-315` treats "running" as finished. Input: only task `{type: Service, sh: "sleep 2; touch finished", restartPolicy: Never}`.
Expected (inferred): it runs until it ends. Observed: exit with success in under 1 ms and `finished` not created (`ServiceNeverExitsAtOnce`). `OnFailure` takes the same branch.

### B3. Kit never exits if a requested service is skipped
`internal/run.go:313-315` keeps every "Always" task pending, also when "skipped", and nothing will restart it.
Input: one service, listed in `tasksToSkip`. Expected (inferred): exit. Observed: still running at the 2 s limit (`SkippedServiceNeverExits`).

### B4. When a service ends, its children run again
`internal/run.go:579` queues children on exit, although `:499` or `:485` already did when it became ready. Input: `svc` (Service, `sleep 1`, Never)
with child `c`. Expected (inferred): one run. Observed: 2 (`ServiceExitRerunsChild`).

### B5. A job with `restartPolicy: Always` delays and sometimes starves its children
`internal/run.go:576-579` calls `restart()` (3 s wait, then queues itself) before `queueChildren()`. Observed: the child first starts 3 s after
the parent succeeded; in cycle 3 `task "c" is blocked by "a" (running)`, so the child missed that run (`AlwaysJobDelaysChild`: a ran 4 times, c 2).

### B6. A watched file replaced by rename is lost
`internal/run.go:150,166-183` handles only Write and Create and never re-adds the watch. Input: write `src.tmp`, rename it over `src` (as many editors do), then write `src`.
Expected: 3 runs. Observed: 1; even the later plain write is missed (`AtomicRenameWatch`).

### B7. The documented type values `job` and `service` are accepted but wrong
`internal/types/task.go:37` documents "service" or "job"; the constants (`task_type.go:6-7`) are capitalised and nothing validates. Input: `slow: {type: job}` still running and
a second parent `fast`. Expected: child waits. Observed: child started before `slow` ended (`LowercaseType`), because `task_node.go:129` does not see a job.
By reading, `type: service` runs as a non-service with default policy Never.

### B8. An HTTP probe has no timeout and ignores cancel
`internal/probe.go:30` uses `http.Get`. Input: a server that accepts and never answers, period 1 s, failureThreshold 1.
Expected: a failure. Observed: none after 10 s, and the loop did not stop after cancel (`HTTPProbeHang`). A hung service is never found dead.

### B9. A TCP probe leaks one connection per probe
`internal/probe.go:27` drops the connection without closing it. Observed: 4 connections still open after the probe ended (`ProbeLeaksConnections`). The garbage collector may close them later.

### B10. `/events` blocks for ever with more than 100 tasks
`internal/server.go:72-77` fills a channel of 100 before anything reads it. Observed: 100 nodes respond, 101 time out (`EventsOver100Nodes`).

### B11. `/logs/{task}` splits lines and goes silent after a re-run
`internal/server.go:119-148`. (a) A partial line at EOF is sent as a full line: `hel` + `lo\n` gives `data: hel`, `data: lo`.
(b) A re-run truncates the file (`run.go:516`) but the reader keeps its old offset; the new output `rerun` was never sent (`LogTail`).

### B12. A re-run is killed when the last other task completes
`internal/run.go:311-325` never puts a task back into `pendingTasks`. Input: `a` (1 s, watches `src`) and `b` (2 s); `src` changes at 1.5 s.
Expected (inferred): the second run of `a` completes. Observed: killed at about 2 s, exit with success (`RerunLostAtExit`).

### B13. Containers: workflow env changes are ignored
`internal/proc/container.go:46-47` hashes only the task, not the workflow `env`, envfile contents or volumes. Input: workflow env `V=1`, then `V=2`.
Expected: recreate. Observed: the old container is started with `V=1` (`ContainerSpecEnvChangeIgnored`).

### B14. Containers: a failed image build is ignored
`internal/proc/container.go:94` copies the build stream but does not read its `error` record. Observed: the build reports an error, then `create start`, result nil
(`ContainerBuildErrorIgnored`). An old image with the same tag would run. The pull at `:141` has the same pattern (not run).

### B15. Containers: output is lost with `tty: true`
`internal/proc/container.go:206` always uses `stdcopy`, but TTY logs are not multiplexed. Observed: output `""` for `hello from tty` (`ContainerTTY`).

### B16. Kubernetes: a selector with only `matchExpressions` panics
`internal/proc/kubernetes.go:188-192` writes to a nil map (`:199-203` has the same pattern). Input: a Deployment without `matchLabels`.
Observed: `assignment to entry in nil map` (`K8sMatchExpressionsPanics`). This crashes kit.

### B17. An empty probe passes validation and panics
`internal/probe.go:42`; `types/task.go:17` does not check probes. Input: `readinessProbe: {}`. Observed: `panic: probe not supported` (`EmptyProbePanics`, synctest).

## Confirmed: low severity (configuration and display)

| # | Where | Input | Expected | Observed | Test |
|---|---|---|---|---|---|
| C1 | `types/ports.go:31-34` | `ports: 70000`, `ports: -1` | range error, as for `"70000"` | port 4464, port 65535 | `Config` |
| C2 | `run.go:333` | `ports: 8080` or no `hostPort` | the real port | prints `http://localhost:0` | `PortPrintedAsZero` |
| C3 | `types/envfile.go:12` | `envfile: .env` | accepted like other string lists (inferred) | JSON type error; the defined type loses `Strings.UnmarshalJSON` | `Config` |
| C4 | `types/strings.go:28-30` | `command: "echo a\necho b"` | error or both lines | second line silently dropped | `Config` |
| C5 | `types/strings.go:28-30` | `"echo  a"` (two spaces); `command: null` | `[echo a]`; unset | `[echo "" a]`; `EOF` error | `Config` |
| C6 | `types/probe.go:80-87` | `?period=500ms`, `?failureThreshold=abc` | honoured or rejected | silently the default (5 s; 20) | `Config` |
| C7 | `types/http_get_action.go:21` | HTTP probe without port | `localhost:80` | serialised as `localhost:0`; the probe itself uses 80 | `Config` |
| C8 | `types/envfile.go:17,21` | absolute envfile, `workingDir: /work` | the absolute path | opens `/work/etc/hostname` | `Config` |
| C9 | `types/envfile.go:51` | envfile changed with same size and mtime | new content | old content; the test sets the mtime by hand | `EnvfileStaleCache` |
| C10 | `util/key_sema.go:22-27` | `semaphores: {s: 0}` | rejected (inferred) | the task waits for ever | `SemaphoreZero` |
| C11 | `proc/container.go:97` | `imagePullPolicy: IfNotPresent` | look for a local image first | always pulls, with no local check (call log) | `ContainerIfNotPresent` (logs only) |
| C12 | `proc/host.go:65-67` | process that exits at once on SIGTERM | stop returns soon | always sleeps the full grace period (default 3 s), on each stop and re-run | `LivenessFailure/Never`: 1 s probe + 1 s grace = 2.0 s |

## Hypotheses (from reading only, not confirmed)

- `probe.go:53-57`: a probe in flight while its task ends can still call back and overwrite the final phase.
- `run.go:160-186`: `watcher.Errors` is never read, so an inotify overflow could block that watcher.
- `run.go:174-176`: `mkdir -p a/b/c` in a watched directory adds only `a`; files in `b` and `c` may be missed.
- `server.go:160-167`: `wg.Add` runs in the server goroutine and can race with `wg.Wait` on a fast shutdown. `Shutdown(ctx)` gets a context that is already cancelled, so it is not graceful.
- `server.go:74-78`: a status change between loading a node's state and storing the stream could be missed by the UI.
- `run.go:76`: envfiles are read before any task starts, so an envfile made by a dependency is rejected.
- `run.go:80`: a task name with `/` needs a subdirectory of `logs` that is not created.
- `proc/host.go:32`: `append(command[1:], h.Args...)` can write into the array of `Task.Command`. The values are the same for each run of a task, so I expect at most a benign race when a task also runs as a hook.
- `proc/host.go:66-67`: SIGKILL goes to the group id after the sleep; if the group is gone, the id could in theory have been reused.
- `proc/container.go:187-195`: a cancel during `ContainerStart` returns before the stop goroutine exists, so the container could stay up.

## Limits

- The first full run of the tests was cut off when the machine restarted (memory was ample after the restart). The interrupted test was
  repeated alone, then the suite was repeated in a private PID namespace, without incident. I found no sign that a test caused the restart.
- One suite run was invalid because my `env.sh` used a relative `GOTMPDIR`; I fixed that and repeated it. Results above are from the valid runs.
- `-race` covered the `RunSubgraph` tests except `AlwaysJob`, `HTTPProbeHang`, `LogTail`, `ProbeLeaks`, `EventsOver100Nodes` and those in `audit3_test.go`, and in
  `internal/types` only the envfile test. `internal/proc` had no `-race` run of its own. The 2 races reported are both A1.
- Early on, the tool that runs my commands saved two long outputs in its own directory outside this one. I did not open them; I printed the source again instead.

## Commands run

All Go commands used `env.sh`: `GOCACHE`, `GOTMPDIR`, `TMPDIR` inside this directory, `GOPROXY=off`, `GOFLAGS=-mod=readonly`, `GOTOOLCHAIN=local`.
`$NS` is `unshare --pid --fork --mount-proc --kill-child`. Test binaries ran from their package directory. Output filters (`grep`, `sed`, `awk`, `cut`, `head`, `tail`) are shortened.

```
cat TASK.md; ls -laR . | head -60
head -20 go.mod; go version; find internal/verified internal/util -type f | xargs wc -l
cat -n / sed -n on every .go file under internal/          (several calls)
mkdir -p .tmp .gocache; date; go vet ./internal/...; go env GOMODCACHE CGO_ENABLED; which gcc
cat > internal/types/audit_test.go; cat > internal/audit_test.go; cat > env.sh
go test -timeout 60s -v ./internal/types
go test -race -timeout 60s -run Race ./internal/types
go test -timeout 110s -v ./internal                        (cut off by the restart)
date; uptime; free -m; ls -la . .tmp; ls -la internal/*_test.go internal/types/*_test.go; grep/tail .tmp/run1.txt
rm -rf .tmp/go-build* .tmp/TestAudit*; cp .tmp/run1.txt .tmp/run0-interrupted.txt
go test -c -o .tmp/internal.test ./internal                (repeated after each test change)
$NS ../.tmp/internal.test -test.timeout 60s -test.v -test.run BackgroundChild; uptime
$NS ../.tmp/internal.test -test.timeout 115s -test.v       (invalid: relative GOTMPDIR)
AUDIT_CHILD=1 $NS ../.tmp/internal.test -test.timeout 20s -test.run PortInUse
sed -i (absolute paths) env.sh; cat > internal/proc/audit_test.go
go test -c -o .tmp/proc.test ./internal/proc
$NS ../../.tmp/proc.test -test.timeout 60s -test.v
$NS ../.tmp/internal.test -test.timeout 115s -test.v
cat > internal/audit2_test.go
go test -c -race -o .tmp/internal-race.test ./internal
$NS ../.tmp/internal.test -test.timeout 60s -test.v -test.run 'DiamondDoubleRunSlow|SemaphoreRetrigger'
$NS ../.tmp/internal-race.test -test.timeout 115s -test.v -test.skip 'Always|HTTPProbe|LogTail|Leaks|Events'
cat > internal/audit3_test.go; go vet ./internal/
$NS ../.tmp/internal.test -test.timeout 60s -test.v -test.run 'Busy|Zero'
cat > REPORT.md; mkdir audit-evidence; mv .tmp/*.txt audit-evidence/; rm -rf .tmp .gocache
ls -la . audit-evidence; find . -newer TASK.md -type f; wc -l REPORT.md
sed -i (small corrections to this report); grep REPORT.md
```
