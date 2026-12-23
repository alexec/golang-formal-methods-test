# Audit of internal/ with TLA+ / TLC

**Method.** I read all Go files under `internal/`, then modelled the suspect parts in TLA+ and checked them with TLC. No repository code or Go tests were run, and no production file was changed.

- `tla/Sched.tla`: main loop, task goroutines, probes, stall timer, watch and interrupt events (`run.go`, `probe.go`, `task_node.go`, `dispatch.go`, `phase.go`).
- `tla/Small.tla`: container stop, Kubernetes delete wait, host stop, `/events`, HTTP probe.
- `tla/Conf.tla`: pure configuration functions.
- `tla/out/<model>.txt`: full TLC output with traces.

**What the evidence means.** "Confirmed" means the source states the behaviour and TLC gives a counterexample in a model of that source. It does not mean the failure was reproduced in the running program.
Every `MC_*` and `SM_*` scenario has a `_bug` model (code as written, property violated) and a `_fix` model (one repair switched on, property holds over the full bounded state space).
The `CF_*` models have no `_fix` control. They only evaluate a hand transcription of the code on sample inputs, so for those the source lines are the real evidence.

**Bounds.** 1-3 tasks, 2-3 runs per task, at most one watch event. Poison pills that are adjacent in the queue are merged. Channel capacity is not modelled. TLC has no notion of time, so the text says where a schedule needs a narrow race.

## Confirmed: scheduling and lifecycle

### 1. A failed probe never restarts the task, and its failure is lost
`run.go:464-484`, `546-551`
- **Expected:** `types/task.go:47` says the task "will be restarted if not" alive. With `restartPolicy: Never`, the failure should make kit exit non-zero.
- **Observed:** the callback sets `failed` and cancels the run. `p.Run` then returns an error with a cancelled context, so line 549 overwrites `failed` with `cancelled` and returns before the restart and `onFailure` code.
- **Schedules:**
  - Policy `Always`, process alive, liveness fails 20 times: the process is killed and never started again. Dependents and kit wait for ever.
  - Policy `Never`, with another task running: the main loop sees `failed` and cancels everything, the phase becomes `cancelled`, and kit returns nil (exit 0, no failure hook). If the main loop reads the phase after the overwrite, it does not exit at all.
- **Evidence:** `MC_liveAlways_bug` (ServiceRestarted), `MC_liveNever_bug` (ProbeFailureReported). The readiness callback has the same code.

### 2. Cancelling a task that waits for a semaphore counts as a failure
`run.go:454-457`
- **Expected:** `cancelled`, as for a cancelled process.
- **Observed:** `sema.Acquire` returns `context canceled` and the phase becomes `failed`.
- **Schedules**, with A and B sharing a one-seat semaphore, A holding it and B waiting:
  - A file watched by B changes. The old B run sets `failed`, B is a job (policy `Never`), and the whole workflow is aborted.
  - Ctrl-C: kit returns `failed tasks: [B]` and runs the graph `onFailure` hook.
- **Evidence:** `MC_semwatch_bug`, `MC_semint_bug` (CancelNotFailure).

### 3. A service with a readiness probe but no ports is "running" at once
`run.go:486-492`
- **Input:** `s: {command: [...], readinessProbe: "http://localhost:8080/ready"}`, `c: {dependencies: [s]}`.
- **Expected:** `c` starts after the probe succeeds.
- **Observed:** `Ports == nil` selects the "no ports to expose" branch, which ignores the probe and queues the children. When the probe later succeeds, line 477 queues them again, so `c` is cancelled and run a second time.
- **Evidence:** `MC_noports_bug` (StartAfterReady), `MC_noportsTwice_bug` (ChildOnce).

### 4. A service that stalls while starting is treated as ready
`task_node.go:53-63`, `verified/phase/phase.go:10-11`, `run.go:299-302`
- **Schedule:** C depends on service S and job J. S prints nothing for 30 s while `starting`, so it becomes `stalled`. J then succeeds and queues C. `Blocked("stalled", false)` is false, so C starts although S was never ready.
- **Expected:** C stays blocked. The completion check at line 299 makes the same mistake (by reading; not checked separately).
- **Evidence:** `MC_stall_bug` (StartAfterReady).

### 5. One failed readiness check restarts all dependents
`probe.go:45-57`, `run.go:474-477`
- **Schedule:** S is ready and C runs. One check fails (the threshold is 20), and the next succeeds. `successes` was reset to 0, so it reaches the threshold again and `callback(true)` runs again. `queueChildren` raises `gen`, the child event is "fresh", and C is cancelled and restarted.
- **Expected:** `types/probe.go:21-23` says a success matters "after having failed", and failure needs the failure threshold. One blip should have no effect.
- **Evidence:** `MC_blip_bug` (ChildOnce).

### 6. Probes outlive their run
`run.go:464-484`. The run context is not cancelled when the run ends, and callbacks do not check that the run is still current.
- **a. Restart lost.** A service crashes. During the `onFailure` hook or the 3 s back-off, the old probe reaches its failure threshold and cancels the context. `restart()` takes the `ctx.Done()` branch and the service is never restarted. This needs the threshold to fall in that window, for example `failureThreshold=1&period=1s`, or a slow hook. `MC_crash_bug`.
- **b. Success becomes failure.** A `type: Service`, `restartPolicy: Never` task with a port exits 0 while another task still runs. With default settings, about 100 s later (20 failures, 5 s apart) it is marked `failed` and kit aborts the workflow with an error. `MC_staleFail_bug`, `MC_staleExit_bug`.
- **c. Stale ready.** A check that succeeded just before a rerun marks the new run `running` and starts the dependents. Narrow race. `MC_staleReady_bug`.

### 7. A task with two parents can still run twice
`run.go:553-572` with `423-432` and `dispatch.go:18-29`
- **Cause:** a parent's phase becomes `succeeded` before `nextGen()`. The `onSuccess` hook runs between the two, as does the 3 s wait for policy `Always`.
- **Schedule:** C depends on P and Q. Q finishes and its `onSuccess` hook runs for some seconds. P's child event arrives; Q looks unblocked, so C starts and records `gen(Q)=0`. Q's hook ends, `gen(Q)` becomes 1, the second event is "fresh", and C is cancelled and run again.
- **Expected:** one run, which is the stated purpose of `dispatches`. Without a hook the window is very small.
- **Evidence:** `MC_gen_bug` (ChildOnce).

### 8. Dependents of a successful `restartPolicy: Always` task are delayed and can be starved
`run.go:569-572`
- **Observed:** `restart()` comes before `queueChildren()`. Children always wait 3 s extra, and the parent's own restart event is queued ahead of them. If the new parent run takes the lock before the main loop reads the child event, the parent is `waiting` or `running` (a job, so blocking) and the event is dropped. This can repeat in every cycle.
- **Expected:** children are queued when the parent succeeds. The delay is certain; the dropped event is a race.
- **Evidence:** `MC_starve_bug` (NotStarved: the parent succeeded twice, the child never ran).

### 9. A service with policy `Never` or `OnFailure` is stopped as soon as it is ready
`run.go:299-318`
- **Input:** request only `{ports: "8080", command: [...], restartPolicy: OnFailure}`.
- **Observed:** when it becomes `running` it is removed from `pendingTasks`, so kit logs "all requested tasks completed" and cancels it.
- **Expected:** a running service has not completed. The code comment equates "complete" with "running" for services, so part of this may be intended.
- **Evidence:** `MC_svcexit_bug`.

### 10. A cancelled Kubernetes task is reported as succeeded
`proc/kubernetes.go:401-403`, `run.go:548`
- **Observed:** a k8s task with ports returns nil on cancel, but `run.go` handles cancellation only if `err != nil`. Ctrl-C or a watch rerun therefore sets `succeeded`, runs the task's `onSuccess` hook, and raises `gen` and queues children for the cancelled run.
- **Expected:** `cancelled`, no hook. A container that exits 0 on SIGTERM takes the same path.
- **Evidence:** `MC_nil_bug` (NoSuccessOnCancel).

## Confirmed: processes and server

### 11. Shutdown can hang in the Kubernetes delete wait
`proc/kubernetes.go:242-248`
- **Schedule:** a manifest changed, and the old object is slow to delete (a finalizer). Ctrl-C. Each `Get(ctx)` now returns a context error, which is not NotFound, so the loop never ends and `wg.Wait()` at `run.go:242` blocks for ever.
- **Expected:** the loop stops when the context ends or on other errors.
- **Evidence:** `SM_kdel_Terminates_bug`.

### 12. Host processes get no grace period, and children can be orphaned
`proc/host.go:35,56-80`
- **a.** `exec.CommandContext` with the default `Cancel` calls `Process.Kill` when the context ends (Go `os/exec/exec.go:501-502`). The main process gets SIGKILL together with the SIGTERM sent by `stop`, so `terminationGracePeriodSeconds` has no effect for it. Example: a database run as `command` cannot shut down cleanly. `SM_host_Graceful_bug`.
- **b.** The goroutine that sends SIGKILL to the group after the grace period is not awaited. A child that ignores SIGTERM and has redirected its output (`sh: "trap '' TERM; (sleep 999 >/dev/null 2>&1) & wait"`) does not hold `cmd.Wait`. Kit exits first and the child survives. `SM_host_NoOrphan_bug`.

### 13. The stop goroutine of an old container run can stop the new run
`proc/container.go:190-195,256-283`, `run.go:374,503-504`
- **Schedule:** a container has exited and is run again (restart or watch). Cancelling the old context wakes the old goroutine, which looks up the container by name. The new run reuses the same container and starts it before the old `ContainerStop` arrives, so the new run is stopped.
- **Expected:** a run stops only its own start. This is a race against several Docker API calls, so it should be uncommon.
- **Evidence:** `SM_cstop_NewRunSurvives_bug`.

### 14. With more than 100 tasks, the UI event stream and shutdown hang
`server.go:72-77` (stream setup), `server.go:160-167` (shutdown)
- **Observed:** `/events` pushes every node into a channel of capacity 100 before anything reads it. With 101 tasks in the subgraph the handler blocks for ever. `server.Shutdown(context.Background())` then waits for that connection, so kit does not exit after Ctrl-C.
- **Expected:** the stream works for any graph size.
- **Evidence:** `SM_sse_HandlerEnds_bug` (100 passes, 101 blocks).

### 15. An HTTP probe never detects a hung server
`probe.go:30`
- **Observed:** `http.Get` has no timeout and does not use `ctx`. If the server accepts the connection and never answers, the loop blocks and no failure is counted.
- **Expected:** the check times out and counts as a failure.
- **Evidence:** `SM_hung_HungDetected_bug`.

## Confirmed: configuration (source reading, with `CF_*` checks)

| # | Place | Input | Expected | Observed | Model |
|---|---|---|---|---|---|
| 16 | `types/task.go:171-202` | `watch: src`, `targets: bin/app`, then edit `src/main.go` | task reruns; `run.go` watches the tree recursively | `Skip` reads only the mtime of `src` itself, which an edit in place does not change, so the task is skipped with a stale target | `CF_skip` |
| 17 | `types/ports.go:29-32` | `ports: 70000` or `ports: -1` | error, as for the string form | `uint16(i)` wraps to 4464 or 65535 | `CF_portrange` |
| 18 | `run.go:327` | `ports: 8080`, or `[{containerPort: 8080}]` | `http://localhost:8080` | logs `http://localhost:0`, because it reads `HostPort` and not `GetHostPort()` | `CF_portlog` |
| 19 | `types/task_type.go:5-8`, `task.go:16-33,204` | `type: service`, the spelling in the comment at `task.go:37` | a service, or a validation error | accepted, but equal to neither constant: never complete while running, policy `Never`; `type: job` does not block dependents while running | `CF_type` |
| 20 | `proc/container.go:46-47,65-79` | change workflow `env`, `volumes` or an env file, then rerun | container is recreated | the hash covers only the task, so the old container and its old settings are reused. The same applies to files behind a Dockerfile: no rebuild | `CF_hash` |
| 21 | `types/strings.go:28-37` | `command: "one\ntwo"` (multi-line string) | all lines used, or an error | only the first CSV record is read; the rest is dropped silently | `CF_lines` |
| 22 | `types/probe.go:84-87,130-134` | `...?period=500ms` | 500 ms, or an error | truncated to 0, which means the 5 s default. Unparsable values are ignored too | `CF_period` |
| 23 | `run.go:487`, `types/task.go:112` | `type: Service`, `ports: []` | becomes running | `Ports` is non-nil but empty: `starting`, no probe, never ready; dependents never start | `CF_emptyports` |

## Findings from source reading only (not modelled)

- **24. `envfile: .env` is rejected.** `types/envfile.go:10`: `type Envfile Strings` does not inherit `UnmarshalJSON`, so only the list form decodes, although the field comment says "(e.g. .env)".
- **25. `ports: [8080]` is rejected.** `types/port.go:31-34`: a number inside a list is decoded as a string and fails, while `ports: 8080` works.
- **26. A valid Deployment can crash kit.** `proc/kubernetes.go:188-192`: if the selector uses only `matchExpressions`, `NestedMap` returns a nil map (checked in apimachinery v0.27.4) and the assignment panics.
- **27. The last line of output is lost on the console** if it has no newline (`log_writer.go:25-34`): the buffer is never flushed. Example: `sh: printf done`.
- **28. `imagePullPolicy: IfNotPresent` always pulls** when no container exists (`proc/container.go:97`): only `Never` is recognised.
- **29. TCP probes do not close their connections** (`probe.go:27`): each check leaves one open until garbage collection.

## Hypotheses (not confirmed)

- **H1.** `log: /dev/null`, which the comment at `task.go:41` suggests, may make every task that prints fail. `run.go:534` calls `file.Sync()`, and fsync on `/dev/null` should return EINVAL on Linux, which `cmd.Wait` would report. Not executed.
- **H2.** Editors that save by rename may end a single-file watch: `run.go:161-178` ignores Rename and Remove, and an inotify watch follows the inode.
- **H3.** `run.go:155-180` never reads `watcher.Errors`. In the pinned fsnotify, `sendError` blocks until someone reads it, so an event queue overflow would stop that watcher for good. The source supports this; the overflow was not produced.
- **H4.** With `tty: true`, `stdcopy.StdCopy` (`proc/container.go:206`) may reject the raw stream and lose the output.
- **H5.** Empty YAML documents (trailing `---`) and CRLF separators probably break manifest loading (`proc/kubernetes.go:139-146`).
- **H6.** If the UI port is in use, `server.go:172` panics. Running host processes have their own process group and would probably survive.

## Checked, no defect found

By reading only: cycle detection and subgraph selection (`dag.go`), environment precedence, `IndexEq`, hook selection, lock order between mutex and semaphore, and event draining at shutdown.

## Limits and deviations

- Docker, Kubernetes, `os/exec` and fsnotify behaviour is an assumption in the models. I checked the `os/exec`, fsnotify and apimachinery points in the installed sources; the Docker behaviour is from general knowledge.
- "Do not run Go": I called `go env GOROOT` and `go env GOMODCACHE` to find those sources. Nothing was compiled, tested or run with Go.
- Two early output listings were too long, and the tool harness saved copies outside this directory by itself. I did not open them.
- My first directory listing showed file times. I did not use them to choose or rank findings.

## Commands run

All in this directory or in `internal/` or `tla/` below it.

1. `ls -laR . | head -100`; `cat TASK.md`
2. `date`; `cat -n run.go server.go`
3. `cat -n` in loops over the other files in `internal/`, `proc/`, `util/`, `verified/`, `types/` (repeated in smaller parts, with `sed -n` for `dag.go` and `kubernetes.go`)
4. `sed -n 1,45p go.mod`; `which go java`; `go env GOROOT`; `go env GOMODCACHE`; `ls` of `github.com/fsnotify` and `k8s.io` in the module cache; `ls -d` for the fsnotify and apimachinery versions; `grep -n` in `os/exec/exec.go`, fsnotify `backend_inotify.go` and apimachinery `unstructured/helpers.go`
5. `mkdir -p tla/tmp`; `sed -n 172,188p` on fsnotify `backend_inotify.go`; heredocs that wrote `Sched.tla`, `gen.py`, `run.sh`; `chmod +x run.sh`; `python3 gen.py`; `ls *.cfg | wc -l`
6. `./run.sh <all MC_*>`: parse error in the model. `grep` on `out/MC_gen_bug.txt`; `date`; `sed -n 183,188p Sched.tla`
7. `sed -i` to fix the operator; `./run.sh <all MC_*>`: model errors (conjunction layout)
8. `sed -i -E` and a `python3` heredoc to fix the layout; `grep -n "==$" Sched.tla`; `./run.sh <all MC_*>`; `grep | sort | uniq -c` on `out/*.txt`
9. `python3` heredocs to edit `gen.py` and write the `SM_*` and `CF_*` models; `python3 gen.py`; heredocs for `Small.tla`, `Conf.tla`, `trace.py`; `./run.sh MC_liveNever_bug MC_liveNever_fix <all SM_* CF_*>`; `python3 trace.py <6 models>`
10. `cat`, `sed -i`, `rm Sched.tla.add` to add two properties (`CompleteOnlyReady` was added but not checked); `python3` heredoc on `gen.py`; `python3 gen.py`; `./run.sh <all MC_*>`; `python3 trace.py <7 models>`; `rm -rf tmp __pycache__`; `date`
11. The heredoc that wrote this report, a `sed -i` that corrected some line numbers, and `grep`, `ls` and `git status` checks

For each model, `run.sh` runs:
`timeout 150 java -XX:+UseParallelGC -Djava.io.tmpdir=$PWD/tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 4 -metadir tmp/$m -config $m.cfg $m.tla > out/$m.txt`
(followed by `grep` and `tail` for the summary line).
