# Audit of the Go workflow engine (`internal/`)

Time used: about 15 of 30 minutes (07:22 to 07:37 UTC). Offline; no production file changed.

## Result

- 37 confirmed findings, each with a failing test. 34 were found by reading and confirmed by a tool, 3 were found by a tool.
- Reading found most defects. The tools mainly confirmed them, and also removed false claims (see "Rejected").
- "Expected" comes from the code's own comments, documented field semantics, or basic process/HTTP behaviour. There was no
  external specification. Findings where the behaviour may be a deliberate limit are marked *(design?)*.

### Tools

| Tool | Why chosen | What it contributed |
|---|---|---|
| Go tests (real engine, real processes, fake Docker and Kubernetes HTTP servers) | runs the production code | confirmed almost everything; its harness also exposed F27 |
| Go native fuzzing (round trip of config types) | cheap, needs no spec | **found** F30 and F33 |
| Go race detector | concurrent engine | confirmed F26; no other race reported in the tests run with it |
| SPIN 6.5.2 (hand-written models) | interleavings of events, phases, cancel | counterexamples for F1, F4, F5, F10; `dispatch.pml` with `-DFIX=1` has no error (130 states) |
| Gomela | automatic channel/mutex models | nothing: no `.csv` verdict for any function |
| `go vet` | cheap | no report |
| TLC, GCatch, Gobra, go2lean, Goose | not run | see "What the tools could not handle" |

Tests assert the **expected** behaviour, so FAIL means "defect confirmed". Tests are in `internal/audit*_test.go` (engine),
`internal/types/audit_test.go`, `internal/proc/audit*_test.go`; output is in `evidence/`. Unless a finding says otherwise,
its class is **found by reading, confirmed by tool** and the tool is a Go test.

## Confirmed: scheduling and task lifecycle

**F1. A child with two parents can run twice.** `run.go:564` and `run.go:580` (`queueChildren`, `nextGen` at 436), `dispatch.go:16`.
- Schedule: a sets phase "succeeded" but has not yet done `gen++`; b finishes and queues c; c starts with the old gen of a; a then does `gen++`
  and queues c; `fresh` is true, so c is cancelled and started again.
- Input: `a: {sh: "true", lifecycle: {onSuccess: h}}`, `h: {sh: "sleep 1.5"}`, `b: {sh: "sleep 0.5"}`, `c: {dependencies: [a, b]}`.
- Expected 1 start of c; observed 2, the first one killed while it ran.
- Evidence: `TestAuditDiamondHookRunsChildTwice`. Without any hook, `TestAuditDiamondStress`: 15 of 5000 runs of a no-op diamond.
  SPIN `models/dispatch.pml`: `assert(starts<=1)` violated, 34-step trail; no violation if phase and gen change in one step.

**F2. Children of a successful `restartPolicy: Always` task wait 3 s, and can be blocked.** `run.go:577-580`: `restart()` runs before `queueChildren()`.
- Input: `a: {sh: "true", restartPolicy: Always}`, `c: {dependencies: [a]}`.
- Expected: c starts when a succeeds. Observed: c finishes after 3.01 s (`TestAuditAlwaysJobDelaysChildren`).
- The restart event is also queued before the child event. If a's new run sets "waiting" first, c is "blocked by a" and its event is dropped
  until a's next cycle. Seen in 1 of 120 engines (`TestAuditAlwaysJobChildStarved`, 3 runs of 40): a rare race, and the test usually passes.

**F3. An event for a "starting" task is dropped, so the service keeps stale input.** `run.go:376-383`.
- The process is already running in "starting" (ports set, probe not yet successful), but the event is discarded. For a child event,
  `lastRuns.record` (376) has already stored the new parent gen, although no run starts.
- Input A: a service with `ports` whose port is not open yet; write to a watched file. Expected 2 starts, observed 1 (`TestAuditWatchWhileStarting`).
- Input B: `build` (watch: src) -> service `s` that is still starting; change src. `build` ran 2 times, `s` started once (`TestAuditParentRerunWhileChildStarting`).

**F4. A service is not restarted after its liveness (or readiness) probe fails.** `run.go:479-480`, `491-492`, `556-558`.
- The callback sets "failed" and cancels the run context. The task goroutine then sees `ctx.Err()==Canceled`, sets "cancelled" and returns before `restart()`.
- Expected (`types/probe.go:11`): "it will be restarted if not" alive. Observed: 1 start in 8 s, after a failure at 1 s.
- Evidence: `TestAuditLivenessFailureRestarts` (`failureThreshold=1`, `period=1s`, closed port). SPIN `models/probe.pml`: `assert(restarted)` violated.
  The readiness path was not run separately; it has the same code.

**F5. A probe failure in the 3 s restart delay cancels the restart of a crashed service.** `run.go:510-518`; probes stop only on `ctx`.
- Input: `sh: "exit 1"`, `ports`, `readinessProbe` with `period=1s&initialDelay=1s&failureThreshold=2`.
- Schedule: crash at 0 s, probe failures at 1 s and 2 s call `cancel()`, `restart()` takes the `ctx.Done` branch.
- Expected repeated restarts (policy Always); observed 1 start in 8 s, permanently down. Evidence: `TestAuditCrashRestartSurvivesProbe`.

**F6. A readiness probe without `ports` does not hold back children.** `run.go:499-504` tests `t.Ports`, not the probe.
- Input: `s: {sh: "sleep 60", readinessProbe: "tcp://localhost:<closed>"}`, `c: {dependencies: [s]}`.
- Expected: c waits. Observed: c runs at once. Evidence: `TestAuditReadinessWithoutPorts`.

**F7. A service that stalls before it is ready unblocks its children.** `task_node.go:56-61` moves "starting" to "stalled"; `verified/phase/phase.go:10-11` and `run.go:306-309` treat "stalled" as up.
- Input: `s: {sh: "sleep 60", ports: <never opened>, stalledTimeout: 1s}`, `j: {sh: "sleep 2"}`, `c: {dependencies: [s, j]}`.
- Expected: c stays blocked. Observed: c runs at 2 s. With the default timeout this needs 30 s without output.
- Evidence: `TestAuditStalledStartingServiceUnblocksChild`.

**F8. The stall timer starts with the workflow, not with the task.** `run.go:213-222`; it is reset only on output (`run.go:530`).
- Input: `a: {sh: "sleep 2"}`, `b: {sh: "sleep 3", dependencies: [a], stalledTimeout: 1s}`.
- Expected: b is "stalled" 1 s after it starts. Observed: never, as the timer fired once while b was "pending".
- Evidence: `TestAuditStallTimerStartsWithTask`.

**F9. An interrupt while a task waits for a semaphore is reported as a failure.** `run.go:466-469`.
- Input: a and b share a semaphore with 1 seat; cancel the kit context while a runs.
- Expected: "cancelled", nil error, no hook (`verified/hook/hook.go`: "for example, an interrupt, no hook runs").
  Observed: `failed tasks: [b]`, and the workflow `onFailure` hook runs. Evidence: `TestAuditInterruptWhileWaitingForSemaphore`.

**F10. A superseded run with a semaphore can make kit exit.** Same line as F9, different trigger and effect.
- Schedule: run 1 passes the `ctx.Err()` check (410); a second event cancels it before "waiting" is visible (433); `Acquire` fails;
  phase "failed" with policy Never; the main loop exits (295-297) although run 2 is queued.
- Evidence: SPIN `models/node.pml` (19-step trail). Reproduced in `annotated/`, a copy with **one added 300 ms sleep** before line 433
  (`TestAuditSemaphoreWindow`): `failed tasks: [a]`. In the unmodified code the window is microseconds: 0 failures in 5000 stress runs.

**F11. A late probe result changes the status of a run that has ended.** `probe.go:21-57`: `ctx` is checked only before the request.
- Input: a probe handler that takes 1 s; cancel the run while the request is in flight.
- Expected: no callback. Observed: `callback(true)` after cancel; in `run.go:488-489` that sets "running" and queues the children.
- Evidence: `TestAuditProbeCallbackAfterCancel` (at `probeLoop` level; the effect in `run.go` is by reading).

## Confirmed: file watching

`TestControlWatch` (plain write to a watched directory or file) passes, so the tests below are not vacuous.

**F12. A write to a target hides a source change.** `run.go:162-171`, `177-184`: one debounce timer, and `IsTarget` is tested only for the last event.
- Input: `watch: [src], targets: [src/out]`; write `src/a`, then `src/out` within 100 ms. Expected a re-run; observed none (`TestAuditWatchTargetWriteHidesSourceWrite`).

**F13. A watched file is lost after an atomic replace.** `run.go:143-147`; only Write and Create are handled.
- Input: `watch: [src/a]`; rename `src/tmp` over `src/a` (as many editors save), then write `src/a`. Expected at least 1 re-run; observed none (`TestAuditWatchAtomicReplaceOfFile`).

**F14. Files in nested new directories are not watched.** `run.go:174-175` adds only the created directory, not its subdirectories.
- Input: `mkdir -p src/x/y/z`, later write `src/x/y/z/f`. Expected a re-run; observed none (`TestAuditNestedNewDir`).

**F15. Deleting a file does not re-run the task** *(design?)*. `run.go:161`, `173`.
- Input: remove `src/a` in a watched directory. Expected ("watch for changes"): a re-run; observed none (`TestAuditWatchDeletedOrRenamed`).

**F16. `targets` with a watched directory skips a stale build.** `types/task.go:179-187` uses the directory's mtime, not its files', while `run.go:127-139` watches the tree.
- Input: `watch: [src], targets: [bin]`; edit `src/main.go` in place after `bin` was built. Expected `Skip()==false`; observed true (`TestAuditSkipWatchedDir`).

## Confirmed: process handling

**F17. Host processes get no graceful termination.** `proc/host.go:35`: `exec.CommandContext` without `cmd.Cancel` sends SIGKILL as soon as ctx is done; the SIGTERM in `stop` (59, 72) races with it. `WaitDelay` does not delay the kill.
- Input: a script whose TERM trap needs 0.5 s; grace period 3 s. Expected: the trap finishes. Observed: killed, trap output absent (`TestAuditGracefulTermination`).

**F18. Descendants that ignore SIGTERM survive kit.** `proc/host.go:57-62`: the SIGKILL to the group is sent by a goroutine that nobody waits for.
- Input: `(trap '' TERM; exec sleep 20) >/dev/null 2>&1 & ...`, grace 1 s; the program exits when `RunSubgraph` returns.
- Expected: dead after 1 s. Observed: alive 3 s after exit (`TestAuditOrphanAfterExit`; also 6 of 6 manual runs of the same helper).
- Note: the test **passes** under `-race`, because the race runtime sleeps 1 s at exit. Run it without `-race`.

**F19. A job that exits 0 with a background child is "failed".** `proc/host.go:39`: `WaitDelay` also starts at process exit.
- Input: `sh: "sleep 6 & exit 0"`. Expected success; observed `failed tasks: [a]` after 3 s (`TestAuditBackgroundChildExitZero`).

**F20. `log: /dev/null` makes a successful task fail.** `run.go:542-544`: the error of `file.Sync()` on a device is returned to the output copier.
- `types/task.go:41` documents `/dev/null`. Input: `sh: "echo one; ...", log: /dev/null`. Expected success; observed `failed tasks: [a]` (`TestAuditDevNullLog`).

**F21. Each successful TCP probe leaks a connection.** `probe.go:27` discards the `net.Conn`.
- Expected: closed after the check. Observed: the server sees no EOF for 3 s (`TestAuditProbeConnClosed`). It stays open until a garbage collection.

**F22. HTTP probes have no timeout.** `probe.go:30`.
- Input: a server that accepts and never answers, `period=1s`, `failureThreshold=1`. Expected a failure; observed none in 15 s (`TestAuditHTTPProbeHangs`). A hung service is never detected.

**F23. `tty: true` loses all container output.** `proc/container.go:166`, `206`: a TTY log stream is raw, but `StdCopy` expects the multiplexed format.
- Observed: `Unrecognized input header: 104`, empty output; the control without tty works (`TestAuditContainerTTY`, fake Docker API).

**F24. A change to workflow-level `env` is not applied to an existing container.** `proc/container.go:46-47`, `65`: the hash covers only the Task, not the spec.
- Input: run with `env: {A: 1}`, then `{A: 2}`. Expected a new container; observed the old one, still `A=1` (`TestAuditContainerSpecEnvChange`, fake Docker API).

**F25. Kubernetes manifests: three defects** in `proc/kubernetes.go` (fake API server).
- (a) 188-192 and 199-203: a Deployment with only `matchExpressions` gives a nil map; `assignment to entry in nil map` panics and stops kit (`TestAuditK8sMatchExpressions`).
- (b) 242-248: the wait for deletion ignores ctx and errors. An object that does not go away (finalizer) blocks shutdown for ever: still blocked 5 s after cancel (`TestAuditK8sDeleteWaitIgnoresCancel`).
- (c) 139-145: a file that ends with a `---` line gives an empty document and `groupVersion shouldn't be empty`; the same file without it is applied (`TestAuditK8sTrailingSeparator`).

## Confirmed: server

**F26. `wg.Add` runs concurrently with `wg.Wait`.** `run.go:205` starts `StartServer` in a goroutine, `server.go:166` adds, `run.go:249` waits.
- Schedule: a short workflow with the UI on. Shutdown may not wait for the server. Evidence: race detector report in `TestAuditUIRace`.

**F27. More than about 128 tasks fail, even if none uses `watch`.** `run.go:114-120` opens one inotify instance per task.
- Input: 130 tasks `{}`; `fs.inotify.max_user_instances` is 128. Expected success; observed `failed to create watcher: too many open files` (`TestAuditManyTasksNoWatch`).
- Class: **found by tool** (an unrelated 100-engine test hit the limit).

**F28. `/events` hangs with more than 100 tasks.** `server.go:78-88`: the initial state is sent to a channel of 100 that has no reader yet.
- Input: 100 nodes works, 101 nodes gives no response, and the handler goroutine never ends (`TestAuditEventsOver100Tasks`).

**F29. `/logs/{task}` stops after a restart, and at a long line.** `server.go:125-155`.
- (a) A restart truncates the log (`run.go:520`), but the open reader keeps its old offset: `new` is not shown (`TestAuditLogTailAfterRestart`).
- (b) A 70000-byte line ends the stream with `bufio.Scanner: token too long`; later lines are not shown (`TestAuditLogLongLine`).

**F31. A UI port in use panics.** `server.go:177-179`: `panic: listen tcp ...: address already in use`. Expected an error return, so that tasks are stopped (`TestAuditPortInUse`).

## Confirmed: configuration

**F30. `ports: null` (an empty `ports:` in YAML) becomes port 0.** `types/ports.go:31-34`: `null` unmarshals into an int without error.
- Expected: no ports. Observed: `Ports=[0]`, so a job becomes a Service with policy Always and the probe `tcp://localhost:0` (`TestAuditPortsNull`).
- Class: **found by tool**: `FuzzPortsRoundTrip` reported `[] -> null`; I then followed `null` to its effect.

**F32. Numeric ports are truncated.** `types/ports.go:31-33`: `99999` becomes 34463 and `-1` becomes 65535 without an error; the string `"99999"` is rejected (`TestAuditPortsRange`).

**F33. `httpGet.path` without a leading `/` is glued to the port.** `types/http_get_action.go:44`.
- Input: `{"httpGet": {"port": 80, "path": "0"}}` probes `http://localhost:800`, a different port. Expected `http://localhost:80/0`.
- Class: **found by tool** (`FuzzProbeRoundTrip`; the fuzz input omitted the port).

**F34. A numeric port is announced as `http://localhost:0`.** `run.go:334` uses `port.HostPort`, not `GetHostPort()`. Input `ports: 8080` (`TestAuditPortsNumberURL`).

**F35. A probe without an action crashes kit.** `probe.go:42`; `Validate` does not check it. Input: `livenessProbe: {initialDelaySeconds: 1}` gives `panic: probe not supported` after 1 s (`TestAuditEmptyProbePanics`).

**F36. Bad probe parameters are silently replaced by defaults.** `types/probe.go:80-87`. `period=500ms` becomes 5 s, `failureThreshold=three` becomes 20, `initialDelay=5` (no unit) becomes 5 s, the default period. Expected an error (`TestAuditProbeString`).

**F37. Accepted or documented forms that do not work.** Small, separate parsing defects, counted as one finding.
- `envfile: .env` is rejected: `type Envfile Strings` (`types/envfile.go:10`) does not inherit `UnmarshalJSON`; `watch: src` works (`TestAuditEnvfileString`).
- `type: service`, as written in the comment at `types/task.go:37`, is accepted but is not `"Service"`: restart policy Never instead of Always (`TestAuditLowercaseType`).
- `ports: [8080]` is rejected, while `8080` and `"8080"` are accepted (`TestAuditPortsNumberList`).
- `types/strings.go:28-30`: `"echo  hi"` (two spaces) gives an empty argument; `"echo a\necho b"` drops the second line without an error; `null` is an error (`TestAuditStringsWhitespace`).

(There is no gap in the count: F30 and F31 are out of order, by section.)

## Hypotheses (reading only, not confirmed)

- H1 `proc/host.go:75-77`: SIGKILL goes to `-pid` one grace period after a normal exit. If the pid was reused as a group id, another group is killed.
- H2 `proc/container.go:190-195`: the stop goroutine of run 1 finds the container by name and could stop run 2. 0 of 50 tries with the fake Docker API.
- H3 `run.go:155-187`: `watcher.Errors` is never read. After an inotify overflow the watcher could block, and later changes would be lost.
- H4 `server.go:81-89`: a status change between the snapshot and `streams.Store` is not sent to that client.
- H5 `proc/kubernetes.go:306-310`, `346-350`: `Load` then `Store` is not atomic, so two pod events could start a log tail twice.
- H6 `run.go:520-523`: if the log file cannot be created, a task with policy Always is not retried, and kit does not exit.
- H7 `proc/container.go:78-80`: a changed Dockerfile directory is not rebuilt while a container with the same hash exists.
- H8 `types/task.go:153`: for containers, `envfile` is read on the host relative to the *container's* `workingDir`.
- H9 `server.go:170`: `Shutdown` gets a context that is already cancelled, so it never waits for open requests.

## Rejected during the audit

- "The last output line without a newline is lost" (`log_writer.go`): false. The next status message flushes it (`TestAuditUnterminatedLastLine` passes).
- "37 of 100 children starve" (first version of the F2 test): an artefact of the inotify limit (F27). With 40 engines the real rate is the one in F2.

## What the tools could not handle

- **Gomela**: skipped the methods of the generic type `DAG` ("receiver ... was not an ident"), package mutexes ("unknown mutex") and gave no
  model, and no message, for `RunSubgraph` and `StartServer`. So it says nothing about the engine.
- **SPIN**: the models are hand-written abstractions: no time, no processes, no data, few tasks. A trail needs confirmation in Go. I wrote each model
  after I suspected the defect, so SPIN did not first reveal any finding. The clean `-DFIX=1` result holds for that model only.
  `node.pml` and `probe.pml` have no corrected variant.
- **Race detector**: most lifecycle defects are ordering errors under correct locks, so it cannot see them. It also hid F18.
- **Fuzzing**: only types with a round-trip property; it stops at the first failure, so known failures had to be filtered. The last ports and probe
  runs (20 s each) passed. The `Strings` fuzz stopped at `" "` and was not continued.
- **GCatch** (not run): needs code and dependencies that build with Go 1.16; this module needs Go 1.26.
- **TLC** (not run): same abstraction as SPIN, so it would repeat the work.
- **Gobra, go2lean, Goose** (not run): the pure functions they fit (`hook`, `phase`, `envvar`) are already small and marked verified. F7 shows the limit:
  `Blocked` satisfies its comment, but the comment is wrong for a service that stalled before it was ready.
- Fake servers replaced Docker and Kubernetes, so F23 to F25 are not confirmed against real daemons.

## Commands

All from this directory unless noted. Environment for Go: `TMPDIR=$PWD/.work/tmp GOCACHE=$PWD/.work/cache GOPROXY=off GOTOOLCHAIN=local`
(`.work` was a scratch directory, now deleted; its results are in `evidence/`).

Reading and set-up:

    cat TASK.md; ls -laR .; cat /opt/vb3-tools/README.md; ls /opt/vb3-tools /opt/vb2-tools; cat /opt/vb3-tools/bin/gomela
    cat -n <each .go file under internal/>            # also with sed -n for ranges
    find internal/verified -type f | xargs ls -la
    head -8 go.mod; go version; which spin; date
    mkdir -p .work/tmp .work/cache; cp go.mod go.sum .work/; cmp go.mod .work/go.mod; cmp go.sum .work/go.sum

Static tools:

    GOFLAGS=-mod=mod go vet ./internal/...
    PATH=/opt/vb3-tools/bin:$PATH timeout 100 gomela $PWD/.work/gomela-<n> ./internal/{.,proc,util}
    cat .work/gomela-<n>/verification.csv .work/gomela-<n>/log.csv; tail .work/gomela-<n>.out

SPIN, for `dispatch`, `dispatch -DFIX=1`, `node`, `probe`:

    spin -a [-DFIX=1] ../../M.pml && gcc -w -O2 -o pan pan.c
    ./pan -m10000 -e -c0; ./pan -i -m10000
    spin [-DFIX=1] -p -g -k M.pml.trail M.pml

Go tests:

    go test -race -c -o .work/internal.test ./internal
    go test -c -o .work/internal-norace.test ./internal
    go test -c -o .work/proc.test ./internal/proc
    ./internal.test -test.v -test.run "^<name>$"      # in .work, 6 in parallel, one process per test of audit_test.go
    ./internal.test -test.v -test.run "^(TestControlWatch|TestAuditPortInUse|TestAuditUIRace)$"   # one process each
    ./internal-norace.test -test.v -test.run DiamondStress
    ./internal.test -test.v -test.run OrphanAfterExit
    ./proc.test -test.v
    go test -v -run Audit ./internal/types
    go test -v -run 'PortsNull|Whitespace' ./internal/types
    go test -run xxx -fuzz "^FuzzPortsRoundTrip$" -fuzztime 20s ./internal/types     # 2 times
    go test -run xxx -fuzz "^FuzzProbeRoundTrip$" -fuzztime 20s ./internal/types     # 3 times
    go test -run xxx -fuzz "^FuzzStrings$" -fuzztime 20s ./internal/types
    go test -v -run 'OrphanAfterExit|Starved|NestedNewDir|LongLine' ./internal
    go test -v -run OldStop ./internal/proc
    go test -v -run Starved ./internal                # 1 time with 100 engines
    go test -count=1 -v -run Starved ./internal       # 3 times with 40 engines
    go test -v -run ManyTasks ./internal
    cat /proc/sys/fs/inotify/max_user_instances

Annotated copy (F10):

    cp -r internal annotated/; rm annotated/internal/*_test.go annotated/internal/*/*_test.go; rm -rf annotated/internal/types/testdata
    grep -rl kitproj/kit/internal annotated | xargs sed -i 's#kitproj/kit/internal#kitproj/kit/annotated/internal#'
    python3 (inserts one time.Sleep in annotated/internal/run.go); diff internal/run.go annotated/internal/run.go
    go test -v -run Window ./annotated/internal

Orphan check (F18), 7 manual runs (1, then 6 in a loop), in a scratch directory with the `s.sh` of the test:

    AUDIT_HELPER=1 ../internal-norace.test -test.run='^TestAuditHelper$'
    ps -o pid,ppid,pgid,etimes,args -p $(cat pid); grep SigIgn /proc/<pid>/status; kill -0 <pid>; kill -9 <pid>

Housekeeping: `python3` and `sed -i` edits of my own test files, `rm -rf internal/types/testdata` (fuzz corpus),
`grep`/`head`/`tail` on result files, `find . -newer TASK.md`, `pgrep -af`, `mkdir evidence; cp <results> evidence/`, `rm -rf .work`.
