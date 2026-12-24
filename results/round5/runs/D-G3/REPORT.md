# Audit with Go fuzzing and Rapid

Scope: `internal/`. Time used: about 24 minutes (06:32 to 06:56 UTC). No production file changed.
Tools: go1.27.5 native fuzzing, `pgregory.net/rapid` v1.3.0, `-race` on the scheduler tests.

## How to read the labels

I read all the source before I wrote a test. Most defects were therefore suspected first, and a
generator and an oracle were then written for them. These are "found by reading, confirmed by
tool", even where the tool supplied the minimal input. Only one finding (F1) was first revealed by
tool output. Rapid's or the fuzzer's extra contribution is noted per finding.

Line numbers refer to the unmodified files. "Seen" is quoted from test output. Severity is my judgement.
A "design" mark means the behaviour is confirmed, but whether it is wrong depends on intent.

| # | Defect | Severity | Label |
|---|---|---|---|
| F1 | Readiness probe ignored for a service with no ports | high | found by tool |
| F2 | Cancel kills the main process at once; no grace period | high | reading, confirmed |
| F3 | kit exits before the final SIGKILL; child processes survive | high | reading, confirmed |
| F4 | A failed probe stops the service and it is never restarted | high | reading, confirmed |
| F5 | A task with two parents runs twice when a parent has a success hook | high | reading, confirmed |
| F6 | Restart events are lost while a service is `starting` | high | reading, confirmed |
| F7 | A target write within 100 ms hides a source change | medium | reading, confirmed |
| F8 | A single watched file: atomic save is not seen | medium | reading, confirmed |
| F9 | Stall timers start with the workflow, not with the task | medium | reading, confirmed |
| F10 | A late reply to an old run's probe marks the new run failed | medium | reading, confirmed |
| F11 | One failed probe after readiness triggers "ready" again | medium | reading, confirmed at probe level |
| F12 | Probes have no timeout | medium | reading, confirmed |
| F13 | TCP probe connections are never closed | medium | reading, confirmed |
| F14 | Interrupt while waiting for a semaphore is reported as a failure | medium | reading, confirmed |
| F15 | `log: /dev/null` makes a successful task fail | high | reading, confirmed |
| F16 | `Skip()` ignores changes inside a watched directory | high | reading, confirmed |
| F17 | `/events` hangs with more than 100 tasks | medium | reading, confirmed |
| F18 | Children of an `Always` job wait 3 s | medium | reading, confirmed |
| F19 | Last output line without a newline is not shown | low | reading, confirmed |
| F20 | Numeric `ports` wraps modulo 65536 | medium | reading, confirmed |
| F21 | `ports: null` makes a service on port 0; other null lists are rejected | medium | reading, confirmed |
| F22 | Multi-line command strings are cut after line 1 | medium | reading, confirmed |
| F23 | `type: service` is accepted but does not act as a service | medium | reading, confirmed |
| F24 | Probe URL: query dropped, sub-second durations become the default | low | reading, confirmed |
| F25 | An empty probe `{}` panics | medium | reading, confirmed |
| F26 | Semaphore with 0 or fewer seats blocks for ever | low | reading, confirmed |
| F27 | `envfile` as a string is rejected; lines without `=` are accepted | low | reading, confirmed |
| F28 | Container: second host port dropped, unknown volume ignored | medium | reading, confirmed |
| F29 | Kubernetes: panic without `matchLabels`; empty document fails | medium | reading, confirmed |
| F30 | Kubernetes: documents of equal kind change order | low | reading, confirmed |
| D1 | Service with policy `Never`/`OnFailure` is stopped once it runs | design | reading, confirmed |
| D2 | Job that leaves a background process fails although it exits 0 | design | reading, confirmed |

## Confirmed: scheduling and lifecycle

**F1. Readiness probe ignored without ports** - `internal/run.go:498-504`. Found by tool.
- Input: `a: {type: Service, sh: "exec sleep 60", readinessProbe: <always HTTP 500>}`, `b` depends on `a`.
- Expected: `b` waits until the probe succeeds.
- Observed: the code tests only `t.Ports != nil`. `a` is `running "no ports to expose"`, and `b` starts and ends before the first probe.
- Evidence: I first saw this phase line in the log rapid printed for `TestRapidProbeRestart` (an F4 test). I then wrote `TestRapid2ReadyBeforeProbe`, which fails with `hasPorts=false`.

**F4. A failed probe stops the service for good** - `run.go:477-496` with `556-559`.
- Input: a service with a TCP probe on closed port 1, `initialDelaySeconds: 1`, `periodSeconds: 1`, `failureThreshold: 1`, default policy `Always`.
- Expected: restart (`types/probe.go:11`: "it will be restarted if not").
- Observed: the callback sets `failed` and calls `cancel()`. `Run` returns, the cancelled context is read as a normal stop, the phase becomes `cancelled`, and `restart()` is not reached. One start in 7 s, and the final result is `nil`. The failure is hidden and the failure hook is skipped.
- Evidence: `TestRapidProbeRestart`, for readiness, and for liveness with `LIVE=1`.

**F5. A child runs twice** - `run.go:564-580` (success is set, then the hook runs, then `nextGen`), `368-376`.
- Schedule: `a` (200 ms) and `b` (instant, `onSuccess` hook of 300 ms) are parents of `c`. `b` is `succeeded` with gen 0 while its hook runs. `a` ends and `c` starts with gens `{a:1,b:0}`. The hook ends, `b` gets gen 1, the event looks fresh, and the running `c` is cancelled and started again.
- Expected: `c` runs once. Seen: `c trace "start\nstart\nend\n"`.
- Evidence: `TestRapidDiamondHook`. The general random-graph test `TestRapidWorkflow` also hit it with no special schedule: it passed 60 checks and failed in a 600-check run (`t3 ran 2 times`).

**F6. Restart events lost in `starting`** - `run.go:376-383`.
- Input A: job `a` (watches `src`) and service `b` (depends on `a`, has a port that is not open yet). Change `src`. `a` runs again and queues `b`, but `b` is `starting`, so the event is dropped. The new gens were already recorded at line 376. Seen: `a ran again (out="1") but b still uses "0"`.
- Input B: a service with a port that watches `src` itself. A change during `starting` logs "changed, re-running" and nothing runs again.
- Expected: the process restarts, or the event is kept. `waiting` is harmless because the process has not started, but `starting` is after that point.
- Evidence: `TestRapidParentRerun`, `TestRapid2WatchTarget` (`hasPort=true`, no target write).

**F7. A target write hides a source change** - `run.go:161-184`.
- Schedule: directory watch on `src`, target `src/out`. Write `src/f`, and 60 ms later write `src/out`.
- Expected: a new run. Observed: one debounce timer holds only the last event. The target event replaces the source event and is then ignored.
- Evidence: `TestRapid2WatchTarget` with `NOPORT=1`: `hasPort=false gap=60: source change lost`.

**F8. Atomic save of a watched file** - `run.go:143-148`, `161-185`.
- Input: `watch: f`. Write `f~` and rename it over `f`, as many editors do.
- Expected: a new run. Observed: none, because only Write and Create are handled and the watch is on the old inode.
- Evidence: `TestRapid2WatchRename`: `ops ["rename"]: no run for the new content`.

**F9. Stall timers** - `run.go:213-222`. The timer is started once per workflow and reset only on output.
- Input: timeout 500 ms, `a` silent for 1.2 s after dependency `dep`.
- Observed: `dep` = 200 ms: stalled after 291 ms, too early. `dep` = 700 ms: the timer fires while `a` is pending, and `a` is never marked stalled.
- Expected: stalled 500 ms after the start in both cases.
- Evidence: `TestRapidStalledTimer`, `TestRapid2StalledNever`.

**F10. Stale probe result** - `internal/probe.go:20-57`, `run.go:477-494`.
- Schedule: the first liveness request takes 600 ms and returns 500. The watched file changes meanwhile and run 2 starts. The late reply then sets the node to `failed`.
- Expected: a cancelled run cannot change the phase. Observed: run 2 is alive, the phase is `failed`, and children stay blocked (the last point follows from `phase.Blocked`; not tested).
- Evidence: `TestRapid2StaleProbe`.

**F11. "Ready" is repeated** - `probe.go:45-57`.
- Input: probe results `ok, fail, ok...` with failure threshold 20. The callback `ready` runs twice.
- Expected: once, because the service never became unready. In `run.go:487-489` each callback calls `queueChildren`, which adds a gen, so dependents would be restarted. The callback count is confirmed (`TestRapidProbeFlap`); the restart of dependents is from reading.

**F12. No probe timeout** - `probe.go:30`. `http.Get` has no timeout and no context.
- Input: a server that accepts and never answers, `failureThreshold: 1`. Seen: no failure after 5 s. A hung service is what a liveness probe should detect. Evidence: `TestRapid2ProbeHang`.

**F13. Connection leak** - `probe.go:27`. The `net.Dial` result is discarded.
- Seen: `21 of 21 probe connections still open after the probe ended`. A garbage collection may close some later. Evidence: `TestRapidProbeFDs`.

**F14. Interrupt reported as failure** - `run.go:466-468`.
- Input: two tasks on a 1-seat semaphore; cancel while the second waits. Seen: `failed tasks: [t2]`, `failed to acquire semaphore: context canceled`.
- Expected: `cancelled` and a `nil` result. From `run.go:272`, the graph `onFailure` hook would also run. Evidence: `TestRapidInterrupt`.

**F15. `log: /dev/null`** - `run.go:529-550`. `types/task.go:41` documents this value.
- Input: `{sh: "echo hi; sleep 0.05; echo ho", log: /dev/null}`. Seen: task `failed: signal: broken pipe`.
- Expected: success. Cause, from reading: `file.Sync()` fails on a device, the output copy stops, and the process gets SIGPIPE. Evidence: `TestRapidLogTarget`.

**F18. Late children** - `run.go:577-580`. `restart()` sleeps 3 s and queues the task itself before `queueChildren()`.
- Input: job `a` with `restartPolicy: Always`, `b` depends on `a`. Seen: `b` starts after 3.01 s, and `a` is already queued to run again.
- Expected: `b` starts when `a` succeeds. Evidence: `TestRapidAlwaysJobChild`.

**D1. Service with policy `Never` or `OnFailure`** - `run.go:306-325`.
- Input: a requested service `exec sleep 60` with `Never`. kit stops it within milliseconds: "all requested tasks completed". Rapid showed `Never`; `OnFailure` takes the same branch (reading). A user would probably expect the service to stay up. Evidence: `TestRapidServiceStaysUp`.

## Confirmed: process handling

**F2. No graceful stop** - `internal/proc/host.go:35`.
- `exec.CommandContext` sends SIGKILL to the main process on cancel. `cmd.Cancel` is not set, so this races with the SIGTERM from `stop`.
- Input: grace 2 s, a TERM handler that needs 200 ms. Expected: the handler completes. Seen: `Run=signal: killed after 13.8ms`, handler not completed. Evidence: `TestRapidGracefulStop`.

**F3. Processes survive kit** - `host.go:57-63`, `75-77`.
- `Run` does not wait for the goroutine that sends the group SIGKILL after the grace period.
- Input: a background child that ignores TERM and has closed stdout. Seen: `Run returned after 61ms with child alive`. In a separate process: `kit exited and 2s later (grace 1s) child 14923 is still alive`.
- Evidence: `TestRapidNoProcessLeft`, `TestConfirmOrphan` (example test for confirmation; run it without `-race` or with `GORACE=atexit_sleep_ms=0`, because the race runtime's 1 s exit delay hides the defect. It passed for that reason at first).

**D2. Background process in a job** - `host.go:39,63`.
- Input: `sleep 3 & exit 0`, grace 1 s. Seen: `exec: WaitDelay expired before I/O complete`, so the task is `failed`. Exit code 0 suggests success. Evidence: `TestRapidExitCode`.

**F19. Partial last line** - `internal/log_writer.go:25-32`. Input: the single chunk `"a"`. Seen: `wrote "a", logged ""`. There is no flush at process end; the log file still has the text. Evidence: `TestRapidLogWriter`.

**F28. Container configuration** - `internal/proc/container.go:233`, `242-252`.
- `ports: ["1", "1:2"]`: one binding, host port 1 is lost, because the map entry is replaced. Evidence: `TestRapidContainerPorts`.
- A mount of volume `w` that is not defined: no bind and no error. Evidence: `TestRapidContainerBinds`.

**F29. Kubernetes manifests** - `internal/proc/kubernetes.go:188-207` and `139-155` (fake local API server).
- A Deployment whose selector has only `matchExpressions`: `assignment to entry in nil map`. The task goroutine has no recover, so kit would crash. Evidence: `TestRapidK8sManifests`.
- A document that has only a comment: `groupVersion shouldn't be empty`; the task fails. Evidence: the same test with `K8S_NOEXPR=1`.

**F30. Order of equal kinds** - `kubernetes.go:439`. `sort.Slice` is not stable. 13 documents (Namespaces and one Secret) are enough to swap two Namespaces. This matters only for kinds that depend on file order, such as custom resources. Evidence: `TestRapidSortManifests`; 15 checks passed, 3000 failed.

## Confirmed: configuration and server

**F16. `Skip()` and directories** - `internal/types/task.go:179-187`.
- Input: `watch: src`, `src/a` modified at t=1, target at t=1, directory mtime t=0. Expected: run. Observed: skipped, because only the directory's own mtime is read, while `run.go:127-142` watches recursively. Editing a file does not change that mtime, so a stale target is kept. Evidence: `TestRapidSkipModel`.

**F17. `/events`** - `internal/server.go:78-88`.
- 101 nodes: the client gets nothing. The handler is blocked at `server.go:87`, sending to a channel of 100 before anything reads it. Evidence: `TestRapidEventsStream` and the goroutine dump in `evidence/ev3.log`.

**F20. Port wrap** - `internal/types/ports.go:31-34`. `FuzzPortsNumber`: `-19 accepted as [65517]` in under 1 s. By the same conversion 65616 becomes 80. The string form rejects out-of-range values.

**F21. Null lists** - `ports.go:31-34`, `strings.go:24-33`. `ports: null` gives `type Service ports [0]`. `command`, `args`, `watch`, `dependencies`, `targets` and `manifests` set to null fail with `EOF`. Expected: the same as an absent field. Evidence: `TestRapidNullIsUnset`.

**F22. Multi-line strings** - `strings.go:28-30`. Only one CSV record is read. `FuzzStringsKeepsInput` found `"0\n\u008e" parsed as ["0"]` in 1.5 s from single-line seeds. So a YAML block `command: |` with two lines silently loses line 2.

**F23. Type spelling** - `task.go:17-33`, `37`, `214-217`. The comment documents `"service" or "job"`, the constants are `Service` and `Job`, and nothing validates the value. `type: service` gives restart policy `Never`, and its dependents never start. `bogus` is accepted too. Evidence: `TestRapidDocumentedType`, `TestRapidTypeSpelling`. `restartPolicy` is also not validated (reading only).

**F24. Probe strings** - `internal/types/probe.go:63-89`. `http://localhost:81/?full=1` requests `/`. `period=1ms` gives 5 s, because it is cut to 0 and 0 means the default. Evidence: `TestRapidProbeURLRespected`, `TestRapidProbeDurations`.

**F25. Empty probe** - `internal/probe.go:42`. `readinessProbe: {}` passes validation, then `probeLoop` panics with `probe not supported`. In `run.go` it runs in its own goroutine, so kit would crash. Evidence: `TestRapid2ProbePanic`.

**F26. Semaphore seats** - `internal/util/key_sema.go:22-30`. `semaphores: {s: 0}`: the job never starts and there is no message about the cause. Evidence: `TestRapidSeats`.

**F27. Envfile** - `envfile.go:10`, `33-38`. `type Envfile Strings` does not inherit `UnmarshalJSON`, so `envfile: .env` fails although `watch: .env` works. A line `A` without `=` is passed to the process as is. Evidence: `TestRapidEnvfileString`, `TestRapidEnvfile`.

## Hypotheses and reading only

None of these was run.

- `types/envfile.go:16`, `task.go:180,191`: an absolute path is joined to `workingDir`, so `/abs/.env` becomes `/wd/abs/.env`. My envfile property covers this, but rapid stopped at the `A` line first.
- `run.go:520-524`: if the log file cannot be created, the task fails without a restart, even with `Always`. By then a service without ports has already let its children start.
- `run.go:457`: the mutex wait does not observe cancellation. Shutdown still ends once the holder is cancelled.
- `run.go:121-150`: on an early return, closed watchers make the watcher goroutines spin until the context ends. `watcher.Errors` is never read.
- `server.go:81-89`: an event sent between the snapshot and `streams.Store` is lost to that client.
- `server.go:126-140`: `/logs` splits a line that is read before it is complete, and stops at a line over 64 KiB.
- `server.go:177-179`: a port that is in use panics and leaves processes running.
- `container.go:206`: with `tty: true` Docker sends a raw stream, which `StdCopy` cannot decode.
- `container.go:46-47`: the hash covers only the task, so a change to workflow-level `env` or volumes reuses the old container.

## Checks that passed

These are limited searches, not proofs.

- `FuzzWorkflowRoundTrip` (45 s, 265,404 runs): no parser panic, and types, host ports and commands survive a round trip.
- `FuzzEnvVar` (20 s, 118,826 runs). `TestRapidProbeRoundTrip` (default checks).
- `TestRapidDAG` (1000): cycle detection and subgraph match a transitive-closure model.
- `TestRapidDispatches` (200): the freshness rule is correct in isolation; F5 is in when gens are written.
- `TestRapidStall`, `TestRapidTitle`.
- The race detector reported no data race in the scheduler tests. `internal/proc` was not run with `-race`.

## What the tools could not handle

- **Native fuzzing** is useful only for the pure parsers. Scheduling and processes are slow and time dependent, so it was not used there. It found inputs only for F20 and F22.
- **Rapid does not control goroutine order.** Schedules were chosen with sleeps, so narrow races can be missed, and timing tests can be flaky. F5 needed more than 60 random graphs without a targeted generator.
- **An oracle is needed for each property.** This is why reading came first. Rapid stops at the first failure, so later defects in the same property need a narrower generator (`NOPORT`, `LIVE`, `K8S_NOEXPR`).
- **Shrinking** repeats real-time tests. `-rapid.shrinktime` did not bound it when a check blocked. `TestRapidEventsStream` hung while shrinking and I stopped it; its failure had already been printed. Use a `-test.timeout`.
- **Docker and Kubernetes**: no Docker daemon was used, so `container.Run` and `stop` were only read. The fake API server covers manifest creation only, not port forwarding, logs, or replacing a resource.
- `index.html`, `color.go` and real terminal output were not tested.

## Files

- `internal/rapid_test.go`, `internal/rapid2_test.go`, `internal/proc/rapid_test.go`, `internal/proc/k8s_test.go`, `internal/types/fuzz_test.go`
- `internal/types/testdata/fuzz/`: the two fuzz failures
- `evidence/`: saved output of the fuzz runs and most scheduler runs. Results of the `types` and `proc` tests and of the `NOPORT`, `LIVE` and `TestConfirmOrphan` failure runs were printed to the console only; the lines quoted above come from there.
  `evidence/TestConfirmOrphan.log` is the early pass explained in F3. `ev3.log` and `EventsStream.2` are the useful `/events` logs.
- `.env.sh`: keeps Go caches and temporary files in this directory. The build cache and temporary directory were deleted at the end.

The tests are expected to fail: each failure is a finding.

Scope note: the command tool itself stored long output outside this directory. I read one such file (the output of my own background command) from there. Nothing else outside was read.

## Commands

`W` is this directory. Commands after the first build ran with `. ./.env.sh` (GOPROXY=off, GOFLAGS=-mod=readonly, caches in `W`).
Output filters (`grep`, `cut`, `head`, `tail`) are left out.

```
cat TASK.md; ls -laR .
date; go version; cat -n / sed / awk on every .go file in internal/; grep -n rapid go.mod
git -C . status                                  # not a repository
mkdir -p .tmp .gocache; write .env.sh; cp go.mod go.sum .tmp/
nproc; go test -race -count=1 ./internal/...; which docker kubectl
go vet ./internal/types
go test -count=1 ./internal/types -rapid.nofailfile
sed -i ... internal/types/fuzz_test.go           # remove the multi-line seed
go test ./internal/types -run=^$ -fuzz=^FuzzWorkflowRoundTrip$ -fuzztime=45s -parallel=2
go test ./internal/types -run=^$ -fuzz=^FuzzPortsNumber$ -fuzztime=20s -parallel=2
go test ./internal/types -run=^$ -fuzz=^FuzzStringsKeepsInput$ -fuzztime=40s -parallel=2
go test ./internal/types -run=^$ -fuzz=^FuzzEnvVar$ -fuzztime=20s -parallel=2
go vet ./internal/proc
go test -count=1 ./internal/proc -rapid.nofailfile -rapid.checks=15 -rapid.shrinktime=10s
go vet ./internal; go test -race -c -o .tmp/i.test ./internal          # three times, after edits
bash .tmp/runall.sh                              # twice; for each test, 4 at a time, in internal/:
  timeout 170 .tmp/i.test -test.run ^NAME$ -test.v -rapid.nofailfile -rapid.checks=N -rapid.shrinktime=S
  # run 1: the 20 tests of rapid_test.go; run 2: rapid2_test.go and TestRapidWorkflow with 600 checks
go test -count=1 ./internal/proc -run 'SortManifests|ContainerPorts' -rapid.nofailfile -rapid.checks=3000
pgrep -af i.test
.tmp/i.test -test.run ^TestRapid{StalledTimer,Watch,EventsStream}$ -test.v -rapid.v -rapid.nofailfile -rapid.checks=6 -rapid.shrinktime=3s -test.timeout 50s
sed -i ... internal/rapid_test.go internal/rapid2_test.go               # NOPORT, LIVE, node counts
gofmt -w internal/proc/k8s_test.go; go vet ./internal/...
GORACE=atexit_sleep_ms=0 .tmp/i.test -test.run ^TestConfirmOrphan$ -rapid.nofailfile -rapid.checks=1 -rapid.shrinktime=3s
NOPORT=1 .tmp/i.test -test.run ^TestRapid2WatchTarget$ -rapid.nofailfile -rapid.checks=12 -rapid.shrinktime=3s
LIVE=1 .tmp/i.test -test.run ^TestRapidProbeRestart$ -rapid.nofailfile -rapid.checks=1 -rapid.shrinktime=3s
.tmp/i.test -test.run ^TestRapidEventsStream$ -rapid.nofailfile -rapid.checks=12 -rapid.shrinktime=3s   # hung
go test -count=1 ./internal/proc -run K8sMani -rapid.nofailfile -rapid.checks=50
pgrep -a i.test; kill -QUIT <my hung i.test>; head / grep / tail on that command's output
sed -i ... internal/proc/k8s_test.go             # K8S_NOEXPR
K8S_NOEXPR=1 timeout 60 go test -count=1 ./internal/proc -run K8sMani -rapid.nofailfile -rapid.checks=50
timeout 40 .tmp/i.test -test.run ^TestRapidEventsStream$ -test.v -rapid.v -rapid.nofailfile -rapid.checks=8 -rapid.seed=7 -test.timeout 25s
cmp go.mod .tmp/go.mod.orig; cmp go.sum .tmp/go.sum.orig; find . -newer TASK.md -type f
mkdir evidence; cp .tmp/... evidence/; rm -rf .tmp .gocache
grep -n on kubernetes.go and types/*.go to check the line numbers in this report; ls; date
```
