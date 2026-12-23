# Audit of `internal/`: scheduling, lifecycle, processes, configuration

**Method.** I read all non-generated Go code, then wrote tests that assert the *expected* behaviour. A FAIL is
therefore the evidence. Tests ran with `-race`; `testing/synctest` was used for the probe loop (F6). Docker and
Kubernetes were replaced by fake HTTP servers on loopback, so no real daemon or cluster was exercised.
Production files are unchanged.

Tests: `internal/audit_test.go`, `internal/proc/audit_test.go`, `internal/types/audit_test.go` (all named `TestA_*`).
Raw output: `.audit/*.log`.

"Expected" comes from code comments, field docs and messages in the tree, or is my judgement where marked **(J)**:
in those cases the behaviour is confirmed, but it could be intended.

## Confirmed: high impact

### F1. Cancel sends SIGKILL at once; the grace period is not honoured (`proc/host.go:35`, with 57-62)
- Input: `sh: "trap 'sleep 0.3; echo cleaned; exit 0' TERM; echo up; while :; do sleep 0.05; done"`, default 3s grace; cancel.
- Expected: SIGTERM, then SIGKILL only after `terminationGracePeriodSeconds`.
- Observed: `Run returned signal: killed after 5.6ms`; the handler never finishes.
- Cause: `exec.CommandContext` kills the leader on ctx.Done by default. `cmd.Cancel` is not overridden, so it races `h.stop`'s SIGTERM.
- Evidence: `TestA_HostGrace`, and `TestA_GracefulStop` through `RunSubgraph`.

### F2. `Run` returns while group members are still alive (`proc/host.go:57-63`)
- Input: a shell with a background child that ignores SIGTERM and has its output redirected; grace 1s; cancel.
- Expected: the group is dead when `Run` returns.
- Observed: the child was still writing after `Run` returned (tick file 2 -> 12 bytes in 300ms). Only the detached goroutine killed it later.
- Consequence (inferred, `main` is not in this tree): `RunSubgraph` waits only for `Run`, so if the program exits then, the SIGKILL is never sent and the child is orphaned.
- Evidence: `TestA_HostSurvivor`.

### F3. A liveness failure never restarts the task (`run.go:477-482`, `556-559`)
- Input: service `exec sleep 100`, `livenessProbe: tcp://localhost:<closed>?period=1s&failureThreshold=1`, default policy Always.
- Expected: restart ("it will be restarted if not", `types/task.go:47`).
- Observed: `failed` -> `cancelled`, one run only in 8s; the workflow stays up with a dead service.
- Cause: `cancel()` makes the run look like a normal cancellation, which returns before `restart()`. Readiness failure (490-493) uses the same path.
- Evidence: `TestA_LivenessRestart`.

### F4. A probe failure with `restartPolicy: Never` exits as success (`run.go:490-493`, `556-558`, `254-279`)
- Input: service with `ports`, `restartPolicy: Never` and a readiness probe to a closed port, `failureThreshold=1`.
- Expected: `RunSubgraph` returns `failed tasks: [s]`.
- Observed: it logs `exiting because task "s" failed`, then returns **nil**. `cancelled` overwrote `failed`, so `onFailure` is not chosen either.
- Same overwrite as F3, different consequence (wrong result rather than no restart).
- Evidence: `TestA_ReadinessFailNever`.

### F5. A directory in `watch` is not compared properly for `targets`, so rebuilds are skipped (`types/task.go:179-187`)
- Input: `watch: d, targets: out`; edit `d/src` in place.
- Expected: newer source means the task runs. The watcher itself walks the tree recursively (`run.go:127-139`).
- Observed: only the mtime of the directory is used, which an in-place edit does not change. The change event fires, the task is `skipped`, and `out` stays `"1"` instead of `"2"`.
- Evidence: `TestA_SkipDir`, `TestA_DirWatchRebuild`.

### F6. Every TCP probe leaks a connection (`probe.go:27`)
- Input: TCP probe, period 1s. This is the default probe for any task with `ports`.
- Expected: the connection is closed. Observed: `5 of 5 probe connections still open after the probe ended`.
- The result of `net.Dial` is discarded. Descriptors accumulate here and in the probed service.
- Evidence: `TestA_ProbeClosesConnections` (synctest).

### F7. One transient probe failure restarts all dependents (`probe.go:48-54`, `run.go:487-489`)
- Input: ready service `s`, dependent service `c`; the probe gets a single HTTP 500, `failureThreshold` 20.
- Expected: no transition below the failure threshold.
- Observed: `successes` resets to 0, reaches the threshold again, and the ready callback repeats. `queueChildren` bumps the gen and `c` is cancelled and restarted (2 runs).
- Evidence: `TestA_ReadinessFlapRestartsChild`.

### F8. A child of two parents runs twice when a parent has an `onSuccess` hook (`run.go:564-580`, `436`)
- Schedule: `p2` sets `succeeded` and starts its hook (1.5s). `p1` succeeds and queues `c`. `c` starts, recording p2's gen as 0. p2's hook ends, `nextGen` runs, and `c` looks "fresh".
- Expected: one run (the stated purpose of `dispatch.go:12-15`). Observed: `c` is cancelled mid-run and run again (2 runs).
- Cause: the phase that unblocks children is published before the gen. Without a hook the window is tiny; the no-hook control passed.
- Evidence: `TestA_ChildRunsOnce`.

### F9. Changes that arrive while a task is `starting` are lost (`run.go:376-383`)
- Input: service with `ports` and `watch: src`; edit `src` 1s after start. The default readiness delay is 5s.
- Expected: the service restarts with the new source. Observed: runs saw only `"1"`; no re-run in the next 9s.
- The process is already executing in `starting`, so dropping the event is not harmless. `lastRuns.record` is also called *before* the `continue`, so by reading, a dropped child event is recorded as a started run.
- Evidence: `TestA_ChangeDuringStarting`.

### F10. A target write hides a source change (`run.go:161-171`, `177-184`)
- Schedule: in one watched directory, write `d/src`, then `d/out` (a target) 20ms later.
- Expected: re-run for `src`. Observed: the second event replaces the debounce timer, `IsTarget` is then true, and nothing runs.
- `IsTarget` must be checked before the pending timer is stopped.
- Evidence: `TestA_TargetWriteHidesSourceChange`.

### F11. Watching a file breaks after an atomic replace (`run.go:145`, `161-185`)
- Input: `watch: src`; write `src.new`, rename over `src` (as many editors and `sed -i` do), later write `src` in place.
- Expected: 2 then 3 runs. Observed: 1 and 1. The watch follows the old inode, and Rename/Remove events are ignored.
- Evidence: `TestA_WatchAtomicReplace`.

### F12. Tasks waiting for a semaphore count as failed on interrupt (`run.go:466-468`)
- Input: `semaphores: {s: 1}`, two services using `s`, graph `onFailure: h`; cancel after 1s.
- Expected: clean stop, no hook ("If kit stops for a different reason ... no hook runs", `verified/hook/hook.go:18`).
- Observed: `failed tasks: [a]` (`failed to acquire semaphore: context canceled`) and the `onFailure` hook runs.
- Evidence: `TestA_SemaphoreCancelNotFailure`.

### F13. `log: /dev/null` makes successful jobs fail (`run.go:542-544`)
- Input: `{sh: "echo hello", log: /dev/null}`. The field doc names `/dev/null` as valid (`types/task.go:41`).
- Expected: success. Observed: `failed tasks: [j]`. `file.Sync()` fails on this device, and the writer returns that error to `exec`.
- Evidence: `TestA_LogDevNull`.

### F14. The readiness probe does not gate services without `ports` (`run.go:499-504`)
- Input: `s` with a `readinessProbe` to a closed port and no `ports`; `c` depends on `s`.
- Expected: `c` waits for readiness. Observed: `s` goes straight to `running` ("no ports to expose") and `c` runs. When the probe later succeeds, children are queued a second time.
- Evidence: `TestA_ReadinessGateWithoutPorts`.

### F15. UI port in use panics the whole process (`server.go:177-179`)
- Input: any workflow with the UI port already bound.
- Expected: an error from `RunSubgraph`. Observed: `panic: listen tcp 127.0.0.1:45033: bind: address already in use`, with a task already started. Tasks have their own process group, so nothing stops them.
- Evidence: `TestA_PortInUse` (subprocess).

### F16. A failed image build is ignored (`proc/container.go:88-96`)
- Input: the build stream contains `{"errorDetail":...,"error":"RUN false: exit 1"}` with HTTP 200, which is how Docker reports build errors.
- Expected: the task fails. Observed: `err == nil`, and the container is created and started from tag `c`, i.e. any stale image. `ImagePull` (141) copies its stream the same way (not tested).
- Evidence: `TestA_DockerBuildError`.

### F17. Shutdown hangs while waiting for a Kubernetes deletion (`proc/kubernetes.go:242-248`)
- Schedule: manifest changed, DELETE accepted, object still present (e.g. a finalizer); cancel.
- Expected: `Run` returns. Observed: still looping 5s after cancel. The error is then a context error, never NotFound, so the loop has no exit, and `wg.Wait` in `RunSubgraph` would block.
- Evidence: `TestA_K8sDeleteWaitIgnoresCancel`.

## Confirmed: medium or low impact

| # | Location | Input | Expected | Observed | Test |
|---|---|---|---|---|---|
| F18 | `run.go:214-222`, `530` | (a) `c` starts at 2s, silent 4s, `stalledTimeout: 1s`; (b) `c` starts at 2s, runs 1.5s, timeout 3s | (a) stalled; (b) not stalled | (a) never stalled; (b) stalled. Timers start with the workflow, not the run | `TestA_Stall` |
| F19 | `run.go:577-580` | job `restartPolicy: Always` with a child | child starts on success | child starts 3.0s later, because `restart()` runs before `queueChildren()` | `TestA_AlwaysJobChildren` |
| F20 | `run.go:306-315` **(J)** | service, `restartPolicy: Never`, `sleep 2; echo x > s.txt` | service stays up until it ends | "all requested tasks completed"; killed as soon as it is `running` | `TestA_ServiceNeverStaysUp` |
| F21 | `run.go:520-524` | service with `log: nodir/s.log` | restart (policy Always) or exit with an error | `failed` once, then idle for ever | `TestA_LogCreateFailure` |
| F22 | `run.go:172-176` | move a tree `new/sub/` into the watched directory, then write `new/sub/f` | re-run | none; only the top new directory is watched | `TestA_WatchMovedInTree` |
| F23 | `run.go:334` | `ports: 8080` (integer) | `http://localhost:8080` | prints `http://localhost:0`; should use `GetHostPort()` | `TestA_AllRunningURL` |
| F24 | `probe.go:30` | HTTP server accepts and hangs; period 1s, threshold 1 | probe failure | no callback in 15s; the request has no timeout | `TestA_ProbeHangingServer` |
| F25 | `probe.go:21-57` | cancel while an HTTP probe is in flight, then the server answers 200 | no callback for an ended run | ready callback fires, which would set `running` and queue children (that part by reading) | `TestA_ProbeStaleCallback` |
| F26 | `server.go:78-88` | `/events` with 101 tasks | stream starts | handler blocks for ever: 100-slot channel filled before it is read. 100 tasks work | `TestA_ServerEventsManyNodes` |
| F27 | `server.go:125-155` | open `/logs/a`, then the task re-runs and truncates a longer log | new output is streamed | nothing; the read offset is beyond the new end | `TestA_ServerLogsAfterRerunAndLongLine/rerun` |
| F28 | `server.go:126-140` | log line of 70,000 bytes | later lines are streamed | stream ends (Scanner 64 KiB limit) | same, `/longline` |
| F29 | `proc/host.go:39` **(J)** | `sleep 4 & exit 0`, grace 1s | success, exit code is 0 | `exec: WaitDelay expired before I/O complete`, so the task fails | `TestA_HostBackgroundChild` |
| F30 | `proc/host.go:35` | the same task run 8x concurrently, `command` of 3 items plus `args` | no shared writes | DATA RACE: `append(command[1:], ...)` writes into the shared backing array. Values written are identical, so no wrong arguments were seen. Reachable when one hook task is shared | `TestA_HostArgsAppendRace` |
| F31 | `proc/container.go:206` | `tty: true` | output shown | output lost: `Unrecognized input header: 104`; TTY logs are not multiplexed | `TestA_DockerTTY` |
| F32 | `proc/container.go:97` | `imagePullPolicy: IfNotPresent`, registry offline | look for a local image first | always pulls, and fails | `TestA_DockerIfNotPresent` |
| F33 | `proc/container.go:46-47` | change workflow-level `env` between runs | container is re-created | old container reused with the old env; the hash covers only the task | `TestA_DockerSpecEnvChange` |
| F34 | `proc/kubernetes.go:139-155` | YAML with a comment-only first document or a trailing `---` | empty document ignored | `groupVersion shouldn't be empty`; the task fails | `TestA_K8sEmptyDocument` |
| F35 | `proc/kubernetes.go:131-148` | `a.yaml` ConfigMap in `ns1`, `z.yaml` Namespace `ns1` | namespace first (comment at 408) | ConfigMap is created first; sorting is per file | `TestA_K8sOrderAcrossFiles` |
| F36 | `proc/kubernetes.go:188-203` | Deployment without `selector.matchLabels` or template labels | an error | `panic: assignment to entry in nil map` | `TestA_K8sMissingLabelsPanics` |
| F37 | `types/envfile.go:10` | `envfile: .env` | accepted, like other `Strings` fields | `cannot unmarshal string into ... types.Envfile`; the defined type loses `UnmarshalJSON` | `TestA_EnvfileString` |
| F38 | `types/task.go:214-223`, `37` | `type: service` (spelling used in the field doc) | a service, or a validation error | accepted, but treated as neither Service nor Job; dependents never start | `TestA_LowercaseType`, `TestA_LowercaseServiceType` |
| F39 | `types/ports.go:31-34` | `ports: 70000`, `ports: -1` | error, as for `"70000"` | become 4464 and 65535 | `TestA_PortIntOverflow` |
| F40 | `types/port.go:31-34` | `ports: [8080]` | accepted, like `ports: 8080` | `cannot unmarshal number into ... string` | `TestA_PortIntList` |
| F41 | `types/strings.go:28-37` | a multi-line string, `a\nb` | both items, or an error | `b` silently dropped | `TestA_StringsMultiline` |
| F42 | `types/strings.go:28-33` **(J)** | `"echo  hi"`; `args: ""` | 2 words; empty list | an extra empty argument; `EOF` error | `TestA_StringsDoubleSpace`, `TestA_StringsEmpty` |
| F43 | `types/probe.go:80-87` | `?period=500ms&initialDelay=500ms`; `?period=abc`; `?failureThreshold=x` | honoured or rejected | truncated to 0, so 5s defaults; bad values silently ignored | `TestA_Probe` |
| F44 | `types/envfile.go:16` **(J)** | absolute `envfile` with `workingDir` set | the absolute path is read | joined to `workingDir`; no such file | `TestA_AbsoluteEnvfile` |
| F45 | `util/key_sema.go:23-27` **(J)** | `semaphores: {s: 0}` | rejected | job waits for ever, no error | `TestA_SemaphoreZero` |

## Hypotheses: from reading only, not reproduced

- H1 `run.go:157-186`: `watcher.Errors` is never read. An fsnotify error (e.g. queue overflow) may block the watcher for good.
- H2 `run.go:119-148`: an early error return leaves earlier watcher goroutines selecting on closed channels, a possible busy loop until exit.
- H3 `server.go:166`: `wg.Add` runs in the server goroutine and may race `wg.Wait`. 20 short runs with `-race` (`TestA_WaitGroupRace`) reported nothing.
- H4 `server.go:170`: `Shutdown` gets an already cancelled context, so it cannot be graceful. `context canceled` was seen in the log; the effect on clients was not tested.
- H5 `server.go:81-89`: a status change between the snapshot and `streams.Store` is not sent to the new client.
- H6 `proc/kubernetes.go:306-310`, `346-350`: `Load` then `Store` is not atomic; two events could start duplicate log tails or forwards. `LoadOrStore` would fix it.
- H7 `types/task.go:153`, `180`, `191`: for image tasks, `workingDir` is a container path but is used on the host for `envfile`, `watch` and `targets`.
- H8 `run.go:602-606`: unknown lifecycle hook names are only logged when the hook fires, not rejected at start.

## Checked, no defect found

- Port `N` / `N:M` and `NAME=value` round trips; env order (spec envfile, spec env, task env).
- Output without a trailing newline: it is flushed by the next status line (`TestA_LastLineWithoutNewline`).
- Cycle detection and subgraph selection: by reading only.
- No data race was reported in any `RunSubgraph` test. F30 is the only race seen, from a direct test of `host.Run`.

## Limits and deviations

- Most confirmations are one execution each; timing-based tests use margins of about a second. No stress runs were done.
- The first engine run hit its 120s timeout because of an error in my own synctest test (socket wait inside the bubble).
  That test and two confounded ones (readiness tests without `ports`, which exposed F14) were corrected and re-run.
  In the fake Kubernetes tests, a YAML `n` read as a boolean, and a cancel sent too early, were corrected as well.
- The first `go vet` ran before I redirected `GOCACHE`, so it wrote to the default Go build cache outside this directory.
  The agent harness also stored some command output outside it. All later caches and temporary files were under `.audit/`.
- `.audit/cache` and `.audit/tmp` were deleted at the end; logs and `env.sh` remain.

## Commands run

`ENV` means `. .audit/env.sh` (GOCACHE, GOTMPDIR, TMPDIR and DOCKER_CONFIG in `.audit`, GOPROXY=off, GOTOOLCHAIN=local).

1. `ls -laR . | head -100`; `cat TASK.md`
2. `cat -n` of all Go files under `internal/` (several calls); `head -12 go.mod`; `go version`
3. `go vet ./...`
4. `mkdir -p .audit/cache .audit/tmp`; heredocs creating `.audit/env.sh` and the test files
5. `ENV; go test -race -timeout 120s -run TestA_ ./internal/ > .audit/internal.log`, then `grep` on the log
6. `sleep 45`; `cat .audit/internal.log | grep ... | head`
7. `ENV; timeout 110 go test -race -timeout 100s -run TestA_ ./internal/types ./internal/proc > .audit/rest.log`; `cat | head`
8. `sed -i ...` on `internal/proc/audit_test.go` (test fixes)
9. `ENV; timeout 110 go test -race -timeout 100s -run 'TestA_(K8s|HostSurv)' ./internal/proc | tee .audit/proc2.log`; `grep`, `tail` on `.audit/internal.log`
10. `python3 .audit/fix.py` (test fixes); `rm internal/audit_unix_test.go` (my own helper)
11. `ENV; timeout 115 go test -race -timeout 110s -run 'TestA_(Readiness|Probe|Server|Port|WaitGroup|Shared|LastLine|Liveness)' ./internal > .audit/internal2.log`; `grep | cut | head`
12. heredocs appending three tests; `gofmt -l internal`
13. `ENV; timeout 100 go test -race -timeout 90s -run 'TestA_HostArgs' ./internal/proc; timeout 60 go test -race -timeout 50s -run 'TestA_(ProbeHang|SemaphoreZ)' ./internal`, both to `.audit/extra.log`
14. `sed -n` on `.audit/internal.log`; `ls` of `internal`; `find . -path ./.audit -prune -o -type f -newer TASK.md -print`; `pgrep -af 'sleep 100'` (none left)
15. `grep` on `.audit/extra.log`; `gofmt -w internal/audit_test.go`
16. `ENV; timeout 60 go test -race -timeout 50s -run 'TestA_(ProbeHang|SemaphoreZ)' ./internal > .audit/extra2.log`; `grep`; `go vet ./internal/...`
17. heredoc writing `REPORT.md`; `rm -rf .audit/cache .audit/tmp .audit/fix.py`; `ls -A . .audit`; `tail -3 REPORT.md`
