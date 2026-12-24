# Audit of `internal/`: scheduling, lifecycle, processes, configuration

Method: TLA+ models checked with TLC 2.19. No Go code was run and no production file was changed.
"Confirmed" means the source shows the behaviour **and** TLC gives a counterexample on a model transcribed
from that source. It does not mean the behaviour was reproduced in a running binary. The models are hand transcriptions.
Where a fix control is listed, the same model with one repair switched on passes to exhaustion, within its bounds.

Models are in `tla/`. `Engine.tla` covers the main loop, bounded event channel, task goroutines, probes, stall timers and file events.
`all_engine.sh` and `all_small.sh` rerun everything. `tla/<run>.out` holds each trace.
`CTL` (a plain two-job chain, all steps interleaved) satisfies seven invariants, so the engine model does not fail trivially.

## Confirmed findings

### Scheduling and lifecycle

**1. A child is not re-run after a parent re-runs, if another parent has a higher counter.** `dispatch.go:16-22, 25-35`, used at `run.go:361-369`
- Cause: `gen` is a separate counter per parent, but `fresh` compares only the maximum over all parents with the recorded maximum.
- Schedule: C depends on jobs A and B. All run once (gens 1,1). Edit B's watched file: B gen 2, C re-runs and records 2. Edit A's file: A re-runs, gen 2. `newest = 2 > 2` is false.
- Expected: C re-runs with A's new output. Observed: the child event is dropped and C stays on stale input.
- Evidence: `E1` violates `ChildUpToDate` (126 states); `E1fix` (compare per parent) passes, 40,212 distinct states.

**2. A mutex and a semaphore with the same name are the same object.** `util/key_lock.go:8`, `util/key_sema.go:27`
- Cause: both use `s.values.LoadOrStore(key, ...)` with the bare key. The first caller sets the number of seats.
- Input 1: `semaphores: {db: 3}`; task S has `semaphore: db`; M1 and M2 have `mutex: db`. S goes first. Expected: M1 and M2 exclude each other. Observed: both run together. In the other order, the semaphore has only 1 seat.
- Input 2: one task with `mutex: db` and `semaphore: db`, mutex created first. Observed: it waits for itself for ever.
- Evidence: `K1` violates `MutexHeld`; `K2` deadlocks in 2 states; `K1fix` and `K2fix` (separate key spaces) pass.

**3. Dependants of a job with `restartPolicy: Always` are not started.** `run.go:575-578`
- Cause: `restart()` waits 3 s and queues the job itself; only then does `queueChildren()` queue the children. The channel is FIFO, so the main loop first sets the job to `waiting`, and then drops the children as blocked.
- Input: A `{sh: "true", restartPolicy: Always}`, C `{dependencies: [A]}`; run C.
- Expected: C starts after A succeeds. Observed: C stays `pending` while A loops.
- Evidence: `E3`: `NoChildStart` holds in all 19,036 states (up to 5 runs, main loop idle when a process exits or a timer fires). `E3fix` (queue children first) reaches a child start. If the main loop is so slow that the next run of A finishes first, C can start.

**4. A probe failure stops the task for good, and the failure is lost.** `run.go:475-493` with `run.go:554-557`
- Cause: the callback sets `failed` and calls `cancel()`. When `p.Run` returns, `ctx.Err()` is `Canceled`, so the phase becomes `cancelled` and the function returns before the restart and `onFailure` code. This applies to liveness and readiness.
- Input a: service with the default policy `Always` and a liveness probe that fails. Expected: restart (`types/task.go:47`: "it will be restarted if not"). Observed: `cancelled`, never restarted.
- Input b: service with `restartPolicy: Never` whose readiness probe fails. The kit run stops, but the final phase is `cancelled`, so `failures` is empty, `RunSubgraph` returns nil, and the graph `onFailure` hook does not run. If the phase is overwritten before the main loop reads it, kit does not stop either.
- Evidence: `E4` violates `Restarted`; `E5` violates `FailureKept`; `E4fix` and `E5fix` pass.

**5. A re-run or shutdown during a semaphore wait is reported as a failure and can stop the whole workflow.** `run.go:464-466`
- Cause: a cancelled `Acquire` sets `failed`. The mutex branch (`run.go:452-454`) correctly sets `cancelled`.
- Schedule: a job with the default policy `Never` waits for a semaphore that another task holds. Its watched file changes. The main loop cancels the old run and sets `waiting`; the old run then writes `failed`; `run.go:288` calls `cancel()`.
- Expected: the new run waits for the seat. Observed: "exiting because task failed". Ctrl-C during the wait also gives `failed tasks: [...]` and the `onFailure` hook.
- Evidence: `E6` and `E6b` violate `NoFalseFailure` and `NoFalseStop`; `E6fix` passes.

**6. A readiness probe is ignored for ordering when the service has no `ports`.** `run.go:496-502`
- Cause: the test is `t.Ports != nil`, not "has a readiness probe".
- Input: A `{command: ..., readinessProbe: "http://localhost:8080/ready"}`, C `{dependencies: [A]}`.
- Expected: C starts once, after the probe succeeds. Observed: A is `running` at once and C starts before the probe. When the probe succeeds, `queueChildren` runs again, so C is cancelled and started a second time.
- Evidence: `E7` violates `ReadyFirst`; `E7b` violates `SingleStart`; `E7fix` passes both.

**7. A service that stalls while `starting` counts as ready.** `task_node.go:53-63`, `verified/phase/phase.go:10-11`, `run.go:299-302`
- Cause: `markStalled` changes `starting` to `stalled`, and `stalled` does not block for a service.
- Schedule: service B (port, slow to open) is silent for 30 s. C depends on B and on job A. A finishes after B is `stalled`.
- Expected: C waits for B's probe. Observed: C starts. The "all requested tasks are running" test also accepts B.
- Evidence: `E8` violates `ReadyFirst`; `E8fix` passes, 669,451 distinct states.

**8. A service with `restartPolicy: Never` or `OnFailure` is killed as soon as it is ready.** `run.go:299-309, 313-318`
- Cause: a `running` service is "complete", and any policy except `Always` removes it from `pendingTasks`. The set becomes empty and kit calls `cancel()`.
- Input: the only requested task is `{command: server, ports: "8080", restartPolicy: OnFailure}`.
- Expected: it keeps running, and restarts on failure. Observed: "exiting because all requested tasks completed", and the live server is stopped.
- Evidence: `E9` violates `ServiceKept`; `E9fix` passes. The comment at line 300 says services are complete when running; if this exit is intended, treat this as a documentation problem.

**9. The main loop can deadlock on its own channel.** `run.go:386`, capacity at `run.go:92`
- Cause: the main loop is the only consumer of `events` and also does a blocking send to it. If task goroutines fill the `2*N` seats while it handles a task event, it blocks for ever. `ctx.Done()` is then not read either, so an interrupt does not finish the shutdown.
- Schedule (one watched job, capacity 2): the first dispatch adds a pill; a file event is already ahead of it; the main loop takes the file event; run 1 sends its `waiting` pill; the channel is full; the main loop sends at line 386.
- Evidence: `E2` (10 states), `E2b` (service and dependant) and `E2c` (no file event) violate `MainNotStuck`. The window is short, so expect this to be rare, but nothing recovers from it. No fix control was run.

**10. A probe callback can act after its run has ended.** `probe.go:21-59`
- Cause: ctx is tested before `time.Sleep` and the dial, not before the callback. The callback writes to the shared node, whatever run is current.
- Schedule: a service with `failureThreshold: 1` and policy `Never` exits 0 during the probe's sleep. The probe wakes, the dial fails, and `succeeded` is overwritten with `failed`. A late callback can also change the phase of a newer run.
- Evidence: `E10` violates `NoLateProbe` (16 states). No fix control was run.

**11. An old run can overwrite `waiting` with `succeeded`, so a dispatched re-run is lost.** `run.go:554-562` against `374-384`
- Cause: the ctx check and the status write are not one step, and the write does not check that the run is current.
- Schedule: the job exits 0 and passes the check at 554; a file event cancels it and sets `waiting`; the old run writes `succeeded`; the next pill sees all tasks complete and kit exits before the new run starts.
- Evidence: `E11` violates `NoLostRerun`; `E11fix` passes. Narrow window.

### Process handling

**12. The termination grace period is not given to host processes.** `proc/host.go:35, 56-61, 65-81`
- Cause: `exec.CommandContext` sends SIGKILL to the process when ctx is done (default `Cancel`, `os/exec/exec.go:501-503`). This races with `h.stop`, which sends SIGTERM and then waits.
- Input: `terminationGracePeriodSeconds: 30` and a server with a SIGTERM handler; press Ctrl-C.
- Expected: up to 30 s to clean up. Observed: the main process is killed at once.
- Evidence: `H1` violates `GraceKept` in 3 states; `H1fix` (no kill by os/exec) passes.

**13. Child processes can survive kit.** `proc/host.go:56-62`
- Cause: `Run` returns when the leader is dead and the pipes are closed. It does not wait for the `stop` goroutine, whose SIGKILL comes after the grace period. kit can exit first.
- Input: `sh: "(trap '' TERM; sleep 1000) >/dev/null 2>&1 & wait"`; press Ctrl-C.
- Expected: the group gets SIGKILL after 3 s. Observed: kit exits and the background process stays.
- Evidence: `H2` violates `NoOrphan`, and so does `H2b` even without finding 12; `H2fix` (wait for `stop`) passes.

**14. The stop goroutine of an old container run can stop the new run.** `proc/container.go:190-195, 256-283`
- Cause: `stop` finds the container by name when ctx is done, also after a normal exit. Restarts reuse the same container (the create conflict is ignored at line 178).
- Schedule: the container exits; `restart()` cancels ctx and queues the task; old `stop` lists the container; the new run starts it; old `stop` calls `ContainerStop`.
- Evidence: `CS` violates `NewRunSafe` in 6 states; `CSfix` (no stop after a normal exit) passes. It depends on Docker API timing.

**15. Shutdown hangs in the Kubernetes delete wait.** `proc/kubernetes.go:242-248`
- Cause: the loop ends only on `IsNotFound`. After cancellation every `Get` returns a context error, so it loops for ever and `wg.Wait()` (`run.go:242`) never returns. A permanent API error has the same effect.
- Schedule: a manifest changed; its object is held by a finalizer; press Ctrl-C.
- Evidence: `KD` violates the liveness property `Leaves`; `KDfix` passes.

**16. File watching can stop with no message.** `run.go:155-179`
- a) `watcher.Errors` is never read. The fsnotify reader sends errors on that unbuffered channel (`backend_inotify.go:177-184, 434-435`). One queue overflow blocks the reader, and no later edit is seen. Evidence: `W1` violates `ReaderLives`; `W1fix` passes.
- b) If `watch` names a file and the editor saves by renaming a new file over it, the watch goes with the old inode (`backend_inotify.go:448-451`). `run.go` ignores Remove and Rename events and does not add the watch again. Evidence: `W2` violates `Seen`; the in-place control `W2ctl` passes.

### Configuration and UI

**17. The wrong URL is printed for ports with no explicit host port.** `run.go:327`, `types/ports.go:33`
- Input: `ports: 8080`, or `[{containerPort: 8080}]`. Expected: `http://localhost:8080`. Observed: `http://localhost:0`, because the code uses `HostPort`, not `GetHostPort()`. Evidence: `CPrintedOK`.

**18. A port number that is out of range becomes a different port.** `types/ports.go:31-34`
- Input: `ports: 70000`. Expected: an error, as the string form gives. Observed: port 4464 (`uint16(i)`); 65536 becomes 0. Evidence: `CRangeOK`.

**19. An empty `ports:` makes the task a service on port 0.** `types/ports.go:31-34`
- Input: `ports:` (YAML null). `encoding/json` calls `UnmarshalJSON` with `null`; decoding it into an int gives no error, so `Port{0}` is appended. Expected: no ports, type Job. Observed: a Service with a TCP readiness probe on port 0. Evidence: `CNullOK`.

**20. `targets` with a watched directory skips a build that is needed.** `types/task.go:178-201`
- Cause: `Skip` reads only the mtime of the directory itself. Editing a file in place does not change it.
- Input: `watch: src`, `targets: bin/app`; edit `src/main.go` in place after a build. Expected: a rebuild. Observed: the watcher starts a run and that run is `skipped`. Evidence: `CSkipOK`.

**21. Probe periods and delays below one second are changed.** `types/probe.go:84-87`
- Input: `tcp://localhost:8080?period=500ms`. Expected: 500 ms, or an error. Observed: `int32(0.5) = 0`, which means the 5 s default. `1500ms` becomes 1 s. Evidence: `CPeriodOK`.

**22. The last output line is lost if it has no newline.** `log_writer.go:19-35`
- Input: `sh: "printf 'fatal: no config'; exit 1"`. Expected: the text is on the console. Observed: it stays in the buffer; there is no flush. The log file does get it. Evidence: `CLogOK`.

**23. The UI event stream hangs with more than 100 tasks.** `server.go:72-77`
- Cause: the handler puts every node in a 100-seat channel before anything reads it. Expected: a stream. Observed: with 101 tasks the handler blocks for ever and sends nothing. Evidence: `SS101` deadlocks; `SS100` passes.

## Hypotheses and code-reading observations (no model; not confirmed)

- `log: /dev/null` (documented as valid at `types/task.go:42`) may fail the task: `file.Sync()` at `run.go:540` should return EINVAL on that device, and the error goes back to the output copy.
- `probe.go:32`: `http.Get` has no timeout and no ctx. A server that accepts but never answers would block the probe, so the liveness check never fails.
- `probe.go:29`: a successful `net.Dial` connection is not closed; each probe leaves one open until garbage collection.
- `types/envfile.go:10`: `type Envfile Strings` does not inherit `UnmarshalJSON`, so `envfile: .env` (a string) should be rejected although the field comment suggests it.
- `types/task.go:153`: for a container task, `envfile` is read on the host relative to `workingDir`, which is a path in the container.
- `container.go:46-47, 78-79`: the container hash covers only the task. Changes to the workflow `env`, to envfile contents, to volume host paths or to files in a Dockerfile directory appear to reuse the old container.
- `container.go:196-209`: with `tty: true` Docker sends a raw stream, so `stdcopy.StdCopy` should fail and the logs are lost.
- `container.go:196-204`: if ctx is cancelled between start and `ContainerLogs`, `Run` returns without waiting for `stop`; kit may exit and leave the container.
- `kubernetes.go:188-203`: a Deployment without `matchLabels` or template labels gives a nil map, and the write to it panics.
- `kubernetes.go:139-155`: an empty YAML document (for example after a final `---`) has no apiVersion and probably fails the whole task.
- `run.go:518-522`: if the log file cannot be created, a service without ports has already been announced as running and its children queued. There is no restart and no `onFailure` hook.
- `server.go:171-173`: a UI port that is in use panics the whole of kit.
- `types/strings.go:28-37`: only the first line of a multi-line string is used, double spaces give empty arguments, and an empty string is an error.
- `semaphores: {x: 0}` is accepted, and each user of `x` waits for ever.

## Limits

- Engine runs use 1 to 3 tasks and 3 to 6 runs. A pass is a result for those bounds only.
- `Prompt = TRUE` runs assume that the main loop is idle when a process exits. Counterexamples there are valid schedules, but passes cover only that subset.
- `E1` also delivers file events only when the engine is at rest.
- Findings 17 to 22 are pure-function transcriptions checked over small domains; TLC adds little beyond reading the code.
- Docker, Kubernetes, kernel and filesystem behaviour is assumed, not tested. Parts of the Go standard library, fsnotify and x/sync were read to check assumptions.
- The first `cat` commands produced too much output, and the tool harness saved copies outside this directory. Those copies were not opened; the files were read again in parts.

## Commands run

In order. Shell heredocs that wrote files are named by the file they wrote.

1. `cat TASK.md; ls -laR . | head -100`
2. `cat -n` on `run.go`, `dag.go`, `dispatch.go`, `probe.go`, `task_node.go`, `log_writer.go`, `func_writer.go`, `server.go`, `terminal.go`, `color.go`, `util/*.go`, `verified/*/*.go`, `types/*.go`, `proc/*.go`; again in parts with `sed -n`, `awk` and `cat -n`
3. `ls /opt/vb2-tools; java -version; nproc`
4. `mkdir -p tla/tmp`; wrote `Engine.tla`, `gen.sh`, `run.sh`, `all_engine.sh` (and a scratch `fix.awk`, removed at once); `chmod +x *.sh`; `date`; `./all_engine.sh`
5. `grep`, `sed -n` on `tla/*.out` and `Engine.tla`; `perl -0pi` edits to `Engine.tla` (model syntax and the fix control); `./all_engine.sh`
6. `sed -i` and `python3 -I` edits to `Engine.tla` and `all_engine.sh`; `ONLY="E1 E1fix E11 E11fix E10" ./all_engine.sh`; `grep` on the traces
7. `perl -0pi` edit to `Engine.tla`; wrote `SharedKey.tla`, `HostProc.tla`, `ContainerStop.tla`, `K8sDelete.tla`, `Sse.tla`, `Config.tla`, their wrapper modules and cfgs, and `all_small.sh`; `./all_small.sh`; `ONLY="E1 E1fix E11fix" ./all_engine.sh`
8. `ls /root/go/pkg/mod/github.com/`; `ls -d /usr/local/go/src/os/exec /root/go/pkg/mod/github.com/fsnotify/*`; `grep` on `go.mod`
9. `grep -n` on `os/exec/exec.go`, `encoding/json/decode.go`, fsnotify `backend_inotify.go`, x/sync `semaphore.go`
10. `python3 -I` (inline trace printer) on `E1`, `E2`, `E8`
11. `python3 -I` edit to `Engine.tla` (`ChildUpToDate` counts process starts; the first version gave a spurious trace); wrote `Watcher.tla`, its wrappers and `trace.py`; `./run.sh` on `W1 W1fix W2 W2ctl`; `./all_engine.sh`; `python3 -I trace.py` on `E1 E2b E5 E6b E10`
12. `sed -i` on `Watcher.tla` and `all_engine.sh`; `./run.sh` on `W1 W1fix W2 W2ctl`; `ONLY=E2c ./all_engine.sh`; `python3 -I trace.py E2c`; `rm -rf tmp *_TTrace*; mkdir tmp`; `ls`; `du -sh .`; `git status --short .`; `date`
13. `grep` on `Watcher.tla` and `W2.out`; `python3 -I` edit to `Watcher.tla`; `./run.sh` on `W1 W1fix W2 W2ctl`; `grep` on `*.tla`; `rm -rf tmp *_TTrace*; mkdir tmp`
14. Wrote `REPORT.md`; `ls -la REPORT.md`; `tail -3 REPORT.md`

Each `run.sh NAME` call runs, in `tla/`:
`timeout 60|120 java -Djava.io.tmpdir=$PWD/tmp -Xmx3g -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 4 -metadir tmp/NAME -config NAME.cfg NAME.tla > NAME.out`
