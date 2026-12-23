# Audit of `internal/` with Promela and SPIN

SPIN 6.5.2, gcc. Offline, Go was not run, no production file changed. About 15 of the 30 minutes were used for modelling.
Models are in `models/`; for each run, `models/out/<run>/` holds `m.pml` (the exact input), `pan.txt` (verifier result) and `trail.txt` (counterexample).

**How to read "confirmed".** SPIN checked hand-written models, not the Go code. "Confirmed" means: the code at the cited line does what the model says (checked by reading), and SPIN gave a schedule that violates the property. No finding was reproduced on a running kit binary.

**What the technique contributed.** 1 finding (F1) was first revealed by SPIN. 21 were found by reading and then confirmed with a model; for about half of those the model is so small that it adds little beyond the reading (marked "thin model"). 12 are reading only.

## Summary

| # | Defect | Where | Severity | Origin | Run |
|---|---|---|---|---|---|
| F1 | Task with two parents runs twice | run.go:562-580, 435-444 | High | **found by tool** | base3 |
| F2 | Failed liveness/readiness probe: service is never restarted | run.go:476-496, 556-559 | High | reading, confirmed by tool | live_always, ready_always |
| F3 | Failed probe with `restartPolicy: Never`: kit exits 0, or hangs | same | High | reading, confirmed by tool | live_never_exit, live_never |
| F4 | `readinessProbe` without `ports`: children start before ready | run.go:498-504 | High | reading, confirmed by tool | noports |
| F5 | One missed probe re-runs all children | probe.go:45-54, run.go:487-489 | High | reading, confirmed by tool | flap |
| F6 | A stalled *starting* service counts as ready | phase.go:10, run.go:306-309 | Medium | reading, confirmed by tool | stall_ready |
| F7 | Late probe callback marks a dead process "running" | probe.go:27-54 | Medium | reading, confirmed by tool | stale_ready, stale_result |
| F8 | Child of a `restartPolicy: Always` job can be lost | run.go:577-580 | Medium | reading, confirmed by tool | always_child |
| F9 | File change during "starting" is lost | run.go:376-383 | Medium | reading, confirmed by tool | lost_start |
| F10 | Failed task with a target is "skipped" on retry; children run | run.go:447, task.go:172-202 | High | reading, confirmed by tool | partial_target |
| F11 | Task waiting for a semaphore is "failed" at shutdown | run.go:466-469 | Medium | reading, confirmed by tool | sema_intr |
| F12 | Log file that cannot be created: no restart, kit hangs | run.go:520-524 | Medium | reading, confirmed by tool | badlog |
| F13 | Processes are SIGKILLed at once; grace period not used | host.go:35-42 | High | reading, confirmed by tool (thin model) | host_grace |
| F14 | Child processes outlive kit, or overlap the next run | host.go:57-63 | Medium | reading, confirmed by tool | host_exit, host_rerun |
| F15 | Stop of the old container run can stop the new run | container.go:190-195, 256-283 | Medium | reading, confirmed by tool | container_stop |
| F16 | Built image is never rebuilt after a source change | container.go:46-80 | High | reading, confirmed by tool (thin model) | image_reuse |
| F17 | Kubernetes delete-wait loop never ends after cancel | kubernetes.go:242-248 | High | reading, confirmed by tool | k8s_delete |
| F18 | Duplicate log tails / port-forwards | kubernetes.go:306-311, 346-351 | Low | reading, confirmed by tool | k8s_dup |
| F19 | UI event stream: blocks above 100 tasks; can lose a status | server.go:78-90 | Medium | reading, confirmed by tool | sse_block, sse_lost |
| F20 | Debounce: a target write discards a source change | run.go:161-184 | Medium | reading, confirmed by tool | debounce |
| F21 | Stall timer is not tied to the start of the task | run.go:213-222 | Medium | reading, confirmed by tool | stall_early, stall_never |
| F22 | Edit in a watched directory is skipped when `targets` exist | task.go:179-201 | High | reading, confirmed by tool (thin model) | dirskip |
| R1-R12 | See "Reading only" | | | reading only | |

The severities are my judgement.

## Found by tool

### F1. A task with two parents runs twice (run.go:562, 568, 572-580, 435-444; dispatch.go:16-27)
- **Input:** jobs A, B, and C with `dependencies: [A, B]`. All succeed. No watches, no failures.
- **Expected:** C runs once. The comment in dispatch.go says that this is the purpose of `fresh`.
- **Observed:** C starts twice. The first C run is cancelled if it is still running.
- **Schedule:** A sets phase `succeeded` (564) but has not yet called `nextGen` (436). B finishes and queues C. The main loop sees A as not blocked, and starts C with gen(A)=0. A now sets gen(A)=1 and queues C. `fresh` sees 1 > 0, so C is cancelled and started again.
- **The window can be long:** A's `onSuccess` hook (568) runs between the two steps, and so does the 3 s wait of `restart()` for policy Always (577). With a slow hook on A, the double run is the normal result.
- **Evidence:** `base3`, `assertion violated (nstart[n]<=1)`. This was the baseline that I expected to pass. In the variant `base3fix`, phase and gen change in one step: 5,059,551 states, 0 errors, full search.

## Found by reading, confirmed by tool

### F2. A failed probe kills the service for ever (run.go:476-496, 556-559)
- **Input:** a service with a `livenessProbe` (or readiness probe) that fails, default policy Always.
- **Expected:** a restart (task.go:47: "it will be restarted if not").
- **Observed:** the callback sets `failed` and calls `cancel()`. `p.Run` returns, `ctx.Err()` is Canceled, and the code sets `cancelled` and returns before `restart()`. Kit stays idle with a dead service.
- **Evidence:** `live_always`, `ready_always`: SPIN reaches `timeout` (nothing can move) with a dead process and policy Always. Control run `restart_ok` (the process exits non-zero by itself) has 0 errors.

### F3. With `restartPolicy: Never`, the probe failure is hidden or kit hangs
- **Input:** as F2, with `restartPolicy: Never`.
- **Expected:** kit exits with "failed tasks" and runs the graph `onFailure` hook.
- **Observed, two outcomes of one race:**
  1. The main loop reads `failed` and cancels everything; the task then overwrites the phase with `cancelled`; the final sweep finds no failure and returns nil (`live_never_exit`).
  2. The task overwrites the phase first; the main loop never sees `failed` and waits for ever (`live_never`).

### F4. `readinessProbe` without `ports` (run.go:498-504)
- **Input:** a service with `readinessProbe: tcp://localhost:8080` and no `ports`, plus a dependent job.
- **Expected:** the job starts after the probe succeeds.
- **Observed:** the code tests only `t.Ports != nil`, sets "running / no ports to expose", and queues the children at once. When the probe succeeds later, `nextGen` runs again, so the children are queued a second time and re-run.
- **Evidence:** `noports`, order assertion violated: the child starts with `isready=0`.

### F5. One missed probe re-runs all dependents (probe.go:45-54, run.go:487-489)
- **Input:** a ready service with a dependent, `successThreshold` 1, `failureThreshold` 20. One probe fails, the next succeeds.
- **Expected:** nothing; the failure threshold was not reached.
- **Observed:** the failure resets `successes` to 0, so the next success equals the threshold again. The callback runs `queueChildren`, the gen increases, and every child is started again (a running child is cancelled first).
- **Evidence:** `flap`, `nstart<=1` violated. The control `svcok` (same graph, no missed probe) has 0 errors.

### F6. A service that stalls while starting counts as ready (phase.go:10, run.go:306-309)
- **Input:** service S (ports, silent and not ready for more than `stalledTimeout`), job J, task C with `dependencies: [S, J]`. J finishes after S becomes `stalled`.
- **Expected:** C waits for S.
- **Observed:** `markStalled` changes `starting` to `stalled`, and `Blocked("stalled", service)` is false, so C starts. For the same reason, the exit check counts S as complete.
- **Evidence:** `stall_ready`, order assertion violated.

### F7. A late probe callback reports a dead process as running (probe.go:27-54)
- **Input:** a service whose probe dial succeeds just before the process exits non-zero.
- **Expected:** phase stays `failed`.
- **Observed:** `probeLoop` does not check ctx again after the dial, and ctx is still live after an exit (also during the 3 s restart wait). The callback writes `running` and queues the children. With policy Never, SPIN also finds a schedule in which the real failure is lost and kit returns nil.
- **Evidence:** `stale_ready` (`alive[n]` violated), `stale_result`. The `stale_result` trace reaches its bad result through completion of a Never service (see D1) while the process is failing.

### F8. The child of a `restartPolicy: Always` job can be lost (run.go:577-580)
- **Input:** job P with `restartPolicy: Always`, and C with `dependencies: [P]`.
- **Expected:** C starts after P succeeds.
- **Observed:** `restart()` runs first: C waits 3 s, and P's restart event is queued *before* C's. If the new P sets `waiting` or `running` before the main loop reads C's event, C is "blocked" and the event is dropped. This can repeat in each cycle.
- **Evidence:** `always_child`: kit idle, P finished once, C never started. The model does not say how probable the schedule is.

### F9. A change during "starting" is lost (run.go:376-383)
- **Input:** a service with `ports` and `watch`. A file is saved after the process started and before it is ready.
- **Expected:** a restart with the new file.
- **Observed:** the event is recorded (376) and then dropped because the phase is `starting` (381). Nothing queues it again. A new run of a parent is lost in the same way (this second case is from reading).
- **Evidence:** `lost_start`, `!dirty[t]` violated.

### F10. A failed task is skipped on retry (run.go:447, task.go:172-202)
- **Input:** `restartPolicy: OnFailure`, `targets: [out]`, command writes `out` and then exits 1.
- **Expected:** the retry runs the command again; dependents wait for a success.
- **Observed:** on the retry `Skip()` sees a new target, the phase becomes `skipped`, children start, and kit can report success.
- **Evidence:** `partial_target`: the child starts although the parent never exited with 0.

### F11. Semaphore waiters are "failed" at shutdown (run.go:466-469)
- **Input:** two tasks with the same semaphore (1 seat). Ctrl-C while the second waits.
- **Expected:** `cancelled`, exit without error, no hook (hook.go:18: on an interrupt, no hook runs).
- **Observed:** `Acquire` returns the ctx error, the phase becomes `failed`, kit returns "failed tasks" and runs the graph `onFailure` hook.
- **Evidence:** `sema_intr`: result is failure although no task failed.

### F12. Log file error (run.go:520-524)
- **Input:** a service (policy Always) with `log: missing-dir/x.log`.
- **Expected:** a retry, or exit with an error.
- **Observed:** phase `failed`, `return` before the restart code. Policy is not Never, so kit does not exit either. A service without ports has already queued its children (503).
- **Evidence:** `badlog`, idle state with a failed task.

### F13. No grace period for host processes (host.go:35-42)
- **Input:** any host task with a SIGTERM handler; Ctrl-C or a watch restart.
- **Expected:** SIGTERM, then SIGKILL after `terminationGracePeriodSeconds` (default 3).
- **Observed:** `exec.CommandContext` sets `Cancel` to `Process.Kill()` (installed Go 1.27.5, `os/exec/exec.go:501`). The code does not replace `cmd.Cancel`, so the process gets SIGKILL as soon as ctx is cancelled.
- **Evidence:** the two source files; `host_grace` shows SIGKILL at time 0 (thin model: it repeats what the source says).

### F14. Child processes survive (host.go:57-63)
- **Input:** `sh: "worker >/dev/null 2>&1 & wait"`, where `worker` ignores SIGTERM. Ctrl-C, or a watch restart.
- **Expected:** the process group is gone when kit exits or when the next run starts.
- **Observed:** nothing waits for the `stop()` goroutine. `cmd.Wait` returns when the shell dies. Kit then exits before the delayed group SIGKILL (`host_exit`), or the next run starts while the old worker still holds its port (`host_rerun`).
- **Limit:** if the worker keeps the output pipe open, `Wait` can last up to `WaitDelay`, which is the same 3 s; the model covers only redirected output.

### F15. Old `stop` against new container (container.go:190-195, 256-283)
- **Input:** a container task that exits by itself and is restarted.
- **Expected:** the stop applies only to the old run.
- **Observed:** the stop goroutine of run 1 starts when its ctx is cancelled, which is when run 2 starts. It finds the container by *name*. If run 2 has already called `ContainerStart`, the stop kills run 2.
- **Evidence:** `container_stop`, `owner!=2` violated. Run 2 makes more API calls before its start than run 1 before its stop, so a slow daemon call is needed.

### F16. The image is not rebuilt (container.go:46-80)
- **Input:** `image: ./app` (a directory with a Dockerfile), `watch: ./app`. Edit a source file.
- **Expected:** a new build and a new container.
- **Observed:** the hash covers only the Task JSON. The stopped container still exists with the same hash, so kit logs "container already exists, skipping build/pull" and starts the old one. A change of workflow-level `env` or `volumes` is missed in the same way.
- **Evidence:** `image_reuse` (thin model).

### F17. Shutdown hangs in the Kubernetes delete loop (kubernetes.go:242-248)
- **Input:** a changed manifest whose old resource is slow to delete (a finalizer); Ctrl-C during the wait.
- **Expected:** the task returns.
- **Observed:** the loop leaves only on NotFound. After the cancel, each `Get(ctx)` returns a context error, for ever. `wg.Wait()` (run.go:249) never returns. Any other permanent API error has the same effect.
- **Evidence:** `k8s_delete`: acceptance cycle for `[] (ctxDone -> <> returned)` with weak fairness.

### F18. Load, then Store (kubernetes.go:306-311, 346-351)
- **Input:** two pod updates close together.
- **Expected:** one log tail and one port-forward.
- **Observed:** both goroutines can pass `Load` before either calls `Store`: log lines appear twice. For ports, the loser fails and its deferred `Delete` removes the winner's mark (this last step is from reading).
- **Evidence:** `k8s_dup`, `tails<=1` violated.

### F19. `/events` handler (server.go:78-90)
- **(a) Input:** a workflow with more than 100 tasks. The handler writes all nodes to a channel of size 100 before it starts to read it. **Expected:** the UI loads. **Observed:** the handler blocks for ever. `sse_block`: invalid end state with capacity 3 and 4 nodes; `sse_block_ok` with 3 nodes passes.
- **(b) Schedule:** a node is encoded, the task then changes phase and the event is broadcast, and only then is the stream stored. **Expected:** the client gets the last state. **Observed:** it shows the old phase until the next change. `sse_lost`.

### F20. A target write discards a source change (run.go:161-184)
- **Input:** a watched directory that also contains a target. The user saves a source; less than 100 ms later the build writes the target.
- **Expected:** a re-run for the source.
- **Observed:** all files share one timer. The target event replaces the source timer, and its callback returns at `IsTarget`. The test must come before `debounceTimer.Stop()`.
- **Evidence:** `debounce`.

### F21. The stall timer starts with kit, not with the task (run.go:213-222)
- **Input A:** a dependency takes 29 s, then a job starts. At 30 s it is reported as "no output for 30s or more" after 1 s (`stall_early`).
- **Input B:** a job starts 31 s after kit and hangs without output. The one-shot timer has already fired, so it is never marked stalled (`stall_never`). A silent re-run after a stall has the same problem.
- **Expected:** the timer starts at the start of each run.

### F22. A change inside a watched directory is skipped (task.go:179-201)
- **Input:** `watch: [src]`, `targets: [bin/app]`. Edit `src/main.go` in place after a build.
- **Expected:** a re-run.
- **Observed:** the watcher queues the task, but `Skip()` compares only the mtime of `src` itself. An in-place write does not change that, so the task is skipped.
- **Evidence:** `dirskip` (thin model; it assumes the usual POSIX rule for directory mtimes).

### Smaller confirmed points
- **`log: /dev/null` fails the task** (run.go:538-544; documented as valid in task.go:41). **Input:** a task with `log: /dev/null` that writes output. **Expected:** output discarded. **Observed:** `file.Sync()` returns EINVAL, so the writer returns an error, the copy stops and `cmd.Wait` returns an error. Found by reading, confirmed by tool: in `fsync_devnull` the verifier makes the real calls through embedded C and gets `write=2 fsync=-1 errno=22`. The step from there to the task failure is from reading.
- **`type: service` in lower case** (task.go:37 documents it so; task_type.go:6-7 accept only `Service`/`Job`; no validation). **Input:** `type: job` on A, and C with `dependencies: [A, B]`. **Expected:** C waits for A, or a validation error. **Observed:** C starts while A runs. Found by reading, confirmed by tool: `lowercase`. A `type: service` task also never counts as complete and gets policy Never (reading).
- **`semaphores: {x: 0}`** (key_sema.go:22-28): no validation. **Expected:** an error. **Observed:** the task waits for ever, because `Acquire(1)` with size 0 blocks until ctx ends. Found by reading, confirmed by tool: `sema_zero`.
- **`watcher.Errors` is never read** (run.go:155-186). **Input:** an inotify queue overflow. **Expected:** watching continues. **Observed:** fsnotify sends the error on an unbuffered channel, so its reader goroutine blocks and no more changes arrive. Found by reading, confirmed by tool: `fsnotify_err` (thin model, plus fsnotify source `backend_inotify.go:157,179,435`).
- **`/logs` after a restart** (server.go, `/logs/{task}`; run.go:520). **Input:** an open log view while the task restarts. **Expected:** the new output. **Observed:** `os.Create` truncates the file but the reader keeps its old offset, so nothing appears until the file is longer than before. Found by reading, confirmed by tool: `tail_trunc` (thin model).

These five are extra to the 21 counted in F2-F22.

## Reading only (not modelled)

These follow directly from the code, but have no tool evidence.

| # | Where | Input | Expected | Observed |
|---|---|---|---|---|
| R1 | envfile.go:10 | `envfile: .env` | accepted, as for other string lists | `type Envfile Strings` does not inherit `UnmarshalJSON`, so a plain string is rejected; only a list works |
| R2 | run.go:334 | `ports: 8080` | prints `http://localhost:8080` | prints `http://localhost:0`: uses `port.HostPort`, not `GetHostPort()` |
| R3 | ports.go:31-33 | `ports: 70000` | error | `uint16(i)` gives port 4464 |
| R4 | port.go:31-33 | `ports: [8080]` | accepted, as `ports: 8080` is | error: a number is decoded into a string |
| R5 | strings.go:28-37 | `command: "go  test"` (two spaces); a two-line string; `command: ""` | same words; all lines; no command | an empty argument; the lines after the first are dropped silently; an EOF error |
| R6 | probe.go:42 (`internal/`) | `livenessProbe: {}` | validation error | `panic("probe not supported")` stops kit |
| R7 | types/probe.go:79-87 | `tcp://localhost:8080?period=500ms` | 500 ms, or an error | 0 s, which means the 5 s default; bad values are ignored |
| R8 | kubernetes.go:188-203 | Deployment without `spec.selector.matchLabels` or template labels | API error | `NestedMap` returns a nil map, and the write to it panics |
| R9 | log_writer.go:25-32 | `printf done` (no newline) | "done" is shown | the last partial line is never written to the terminal |
| R10 | container.go:97 | `imagePullPolicy: IfNotPresent` | pull only if missing | pulls whenever a container must be created |
| R11 | server.go, `ListenAndServe` | UI port already in use | error message | `panic(err)` stops kit and leaves tasks running |
| R12 | server.go, `/logs` scanner | a log line longer than 64 KiB | line shown | `bufio.Scanner` returns ErrTooLong and the stream ends |

## Hypotheses and design questions (not claimed as defects)

- **D1.** A requested service with `restartPolicy: Never` or `OnFailure` makes kit exit as soon as it is ready (run.go:306-316), which kills the service (`svc_onfailure` confirms the behaviour). The comments suggest that this may be intended.
- **H1.** If a dependency changes at the same moment as the last requested task finishes, kit exits with old output (`watch_complete`). This race cannot be avoided completely.
- **H2.** If a job fails and Ctrl-C arrives before run.go:556, the failure is reported as `cancelled` and kit returns nil (`intr_fail`). Very small window.
- **H3.** While a dependency re-runs, a child that was just started keeps running (`watch_dep`). It is queued again afterwards, so this looks intended.
- **H4.** Editors that save by rename can remove the watch on a single watched file; kit does not add it again.
- **H5.** `mkdir -p a/b/c` in a watched directory: only `a` is added, so deeper directories may be missed.
- **H6.** `StartServer` calls `wg.Add(1)` in its own goroutine, which can race with `wg.Wait()` on a quick shutdown.
- **H7.** With `tty: true`, `stdcopy.StdCopy` (container.go:206) probably cannot read the raw stream, so the logs would be lost.
- **H8.** `net.Dial` results in probe.go:27 are never closed. The descriptors stay open until garbage collection.

## Clean results

Full searches with 0 errors, for these small configurations only:
- `jobfail` (failed parent, child must not run): 1,762 states.
- `jobretry` (OnFailure retry, then the child): 112,036 states.
- `svcok` (service, then a dependent job): 27,574 states.
- `restart_ok` (service exits non-zero, is restarted): 140,332 states.
- `base3fix` (F1 with an atomic update): 5,059,551 states.

No run found a deadlock of the `events` channel. The model uses a queue of 8, not the 2 x N of the code, so this is weak evidence.

## What the tool could not handle, and why

- **It does not read Go.** Each model is a manual translation. A translation error can hide or invent a defect, and there was no check of the models against real executions.
- **Data handling.** JSON/YAML/CSV decoding, URLs, integer conversion and nil maps are not concurrency problems. Promela has no strings, so R1-R8 were left to reading. This is most of `types/`.
- **External systems.** Docker, Kubernetes, the kernel and fsnotify are small assumptions in the models (F13-F18), not checked behaviour.
- **Time.** SPIN has no real clock. F13 and F21 use a tick counter; elsewhere any delay is possible, so SPIN shows that a schedule exists, not how probable it is.
- **State space.** The first `lost_start` run reached the 4 GB memory limit after 25 million states. Its "errors: 0" was not a pass; with one task fewer it found F9. The engine models have 1-3 tasks, at most 4 runs per task, and at most 2 file changes. `lowercase` needed 20 million states.
- **One error at a time.** SPIN stops at the first violation, so other defects in the same configuration can be hidden. I used separate configurations for this reason.
- **Not modelled:** mutexes (`mutex:`), lifecycle hooks, the `statusEvents` channel, image pull/build, and more than one container.
- **False alarms, all from my models:** an early `sema_intr` run ended in an invalid end state because the model's Ctrl-C process could not finish, and the first `fsnotify_err` model could never choose the overflow. Both were corrected and run again.

## Every command I ran

All ran with `internal/` or `models/` as the current directory. The text of the inline edits is summarised.

1. `ls -la; cat TASK.md; find . -type f ... | xargs wc -c`
2. `date; cat -n run.go; which spin gcc; spin -V`
3. `cat -n` / `sed -n` of every `.go` file under `internal/` (some printed twice, because the first output was too long); `head -30 ../go.mod`; `grep -n "EventSource\|gen\b\|phase" index.html | head -30`
4. Installed tools and module cache, read only: `ls -d /root/go/pkg/mod /usr/local/go /usr/lib/go*`; `cat /usr/local/go/VERSION`; `grep` in `os/exec/exec.go`, fsnotify `backend_inotify.go`, apimachinery `unstructured/helpers.go` and `x/sync/semaphore/semaphore.go`; `ls` of the fsnotify and `golang.org/x` cache directories
5. `mkdir -p models`; here-documents that created `models/*.pml` and `models/*.sh`; `chmod +x`
6. `python3 -` (three inline scripts) and `sed -i` to edit files in `models/` only
7. `models/run.sh <run> <model> [-D...]`, which runs: `spin <-D...> -a m.pml`; `gcc -O2 -w -DVECTORSZ=2048 -DMEMLIM=4000 -DBFS_NONE -o pan pan.c`; `timeout 120 ./pan -m2000000` (with `-a -f` for `k8s_delete`); on an error `spin -t -p -g -w <-D...> m.pml`
8. `models/scenarios.sh` (all engine runs, twice; the first time with earlier versions of some configurations)
9. `models/small.sh` (all small models, once)
10. Single `run.sh` calls: `base3`, `jobfail`, `jobretry`, `svcok` (first two attempts stopped on syntax or name errors in the model), `fsnotify_err`, `sema_intr`, `watch_jobs` (result deleted; same behaviour as `watch_dep`), `watch_dep`, `lost_start` (twice), `live_always`, `ready_always`, `badlog`, `restart_ok`, `stale_ready` (once with a wrong option, then again in `scenarios.sh`), `live_never_exit`
11. `models/sum.sh <run>...` (short form of a trail), and `cat`, `head`, `tail`, `grep`, `ls` on `models/out/*`
12. `sleep`, `pgrep -f scenarios.sh`, `date`, `time`, `du -sh .`, `rm -rf out/watch_jobs`
13. `find internal -newer TASK.md -type f` (no result: no production file changed)
14. A here-document that wrote this `REPORT.md`, and `ls`, `wc`, `date` to check it

Outside this directory: the agent harness stored long command output in its own directories. I did not create or read those files.
