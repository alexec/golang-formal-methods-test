# Audit of `internal/`: TLA+ / TLC

**Method.** Go was not run. Each concurrency finding is a small hand-written TLA+ model of the cited lines,
checked with TLC 2.19. Every model has a control variant (`Fixed`/`Fix*` = TRUE) in which the same property
holds, except where noted. So TLC confirms the *schedule in the model*; the link from model to code is by
reading. Library behaviour was read from the installed Go 1.27.5 source and the module cache.

- Models: `tla/*.tla`; runner: `tla/run.sh`; results: `tla/out-summary.txt`; traces: `tla/out/<label>_FALSE.log`.
- 20 checks were run in 2 variants each. As coded, 19 are violated and 1 passes (`Diamond_live`: the child
  does run at least once). With the control, all 20 pass.
- No production file was changed.

Section A = confirmed with TLC. Section B = confirmed by reading only (sequential code, no model).
Section C = hypotheses or unclear intent.

## A. Confirmed with a TLC counterexample

### A1. Host task: shutdown hangs and background children survive once the shell has exited (high)
- **Where:** `internal/proc/host.go:41-53` (`cmd.Cancel`, no `WaitDelay`, `cmd.Wait`)
- **Expected:** cancelling the run kills the process group and `Run` returns.
- **Observed:** when the group leader exits, `exec.Cmd.Wait` receives from `ctxResult`, which retires the
  watcher that would call `Cancel`. It then waits for EOF on the output pipe, with no time limit. A background
  child holds that pipe, so a later cancel signals nobody. `wg.Wait()` (`run.go:255`) never returns.
- **Input:** `sh: "sleep 1000 & exit 0"`, then Ctrl-C (or a watch event: the new run waits on `node.mu` for ever).
  If the child redirects its output, `Run` returns but the child is never killed.
- **Evidence:** `HostWait_stop_FALSE`, `HostWait_orph_FALSE`: LeaderExit, CtxCancel, WaitProc (watcher retired),
  stuttering with `child="run"`. Library: `os/exec/exec.go` `watchCtx` 807-812, `Wait` 950-962, `awaitGoroutines` 993-995.

### A2. A task killed by its liveness or readiness probe is never restarted (high)
- **Where:** `internal/run.go:473-478, 486-489` with `551-555`
- **Expected:** "it will be restarted if not [alive]" (`types/task.go:47`, `types/probe.go:11`).
- **Observed:** the callback sets `failed` and calls `cancel()`. When `p.Run` returns, `ctx.Err()` is `Canceled`,
  so the run is treated as a normal stop: phase `cancelled`, no `restart()`, no `onFailure` hook.
  With policy `Always` the service stays down and kit keeps waiting.
- **Input:** service, default restart policy, `livenessProbe: tcp://localhost:8080?failureThreshold=1&period=1s`; the server deadlocks.
- **Evidence:** `Probe_restart_FALSE`: ProbeFail, Cancelled, then no restart.

### A3. With `restartPolicy: Never`, a probe failure is lost and kit reports success (high)
- **Where:** `internal/run.go:475-476, 552-553, 259-285, 294`
- **Expected:** kit exits with `failed tasks: [x]` and runs the graph `onFailure` hook.
- **Observed:** the later `cancelled` overwrites `failed`, so the final scan finds no failure and returns `nil`, with no hook.
  If the overwrite happens before main reads the poison pill, kit does not exit at all.
- **Input:** as A2 with `restartPolicy: Never`.
- **Evidence:** `Probe_report_FALSE`, `Probe_exit_FALSE`. For host tasks, `stop` sleeps for the grace period, so the
  no-exit variant needs a short stop (e.g. `terminationGracePeriodSeconds: 0`, or a container). The false success does not.

### A4. A probe failing during the 3 s restart backoff cancels the restart (high)
- **Where:** `internal/run.go:506-514, 479, 491`
- **Expected:** a crashed task restarts after 3 s.
- **Observed:** the run context stays live during the backoff, so its probes continue against the dead process. When the
  threshold is reached the callback calls `cancel()`, and `restart()` takes its `ctx.Done()` branch. No restart is ever sent.
- **Input:** service with `failureThreshold=1&period=1s` that exits with code 1.
- **Evidence:** `Probe_backoff_FALSE`: ProcExit, ProbeFail, BackoffDone, end with `restarted=FALSE`.

### A5. Hook output goes to a closed file, which can kill the hook (high)
- **Where:** `internal/run.go:521` (`defer file.Close()`) with `563-567`
- **Expected:** the hook runs to its end and its output is kept.
- **Observed:** the hook goroutine uses the run's `out`. The run goroutine does not wait for it and closes the file
  (at once when there is no restart, otherwise after 3 s). `file.Write` then fails, the `os/exec` copy goroutine stops,
  the pipe is closed, and the next hook write gets SIGPIPE/EPIPE. The log is `lifecycle hook failed: ... file already closed`.
- **Input:** job `sh: "true"`, `lifecycle.onSuccess: notify`; `notify` is `sh: "echo a; sleep 1; echo b; touch done"`. `done` may never appear.
- **Evidence:** `Hook_FALSE`: Spawn, Close, HookWrite with `file="closed"`.

### A6. Shared env file cache is overwritten by `append`: one task gets another's variables (high)
- **Where:** `internal/types/envfile.go:16-18, 49-53`, appended to at `types/spec.go:39`, `types/task.go:158`, `types/environ.go:17`
- **Expected:** each task gets the file's variables plus its own.
- **Observed:** with exactly one env file the cached slice itself is returned. If it has spare capacity (3 lines give cap 4,
  5-7 lines give cap 8), concurrent appends write to the same array cell. It is also an unsynchronised data race.
- **Input:** workflow `envfile: [.env]` with 3 variables, no workflow `env`; container tasks X (`env: {NAME: x}`) and Y (`env: {NAME: y}`).
  Both `types.Environ` results share the array. A container keeps its slice through the image pull (`container.go:73-167`),
  so X can be created with `NAME=y`. For host tasks the window is very short (`host.go:25-40`).
- **Evidence:** `Envfile_FALSE`: X appends, Y appends, X reads Y's cell.

### A7. A service with a readiness probe but no `ports` releases its children before it is ready (high)
- **Where:** `internal/run.go:494-500`
- **Expected:** children wait for the readiness probe.
- **Observed:** the branch tests only `t.Ports`. The service is set to `running` ("no ports to expose") and children are queued at once.
  When the probe later succeeds, `gen` rises and the children are cancelled and run again.
- **Input:** `db: {command: ..., readinessProbe: "tcp://localhost:5432"}`, `app: {dependencies: [db]}`.
- **Evidence:** `Ready_ports_FALSE`.

### A8. One failed readiness probe restarts all dependants (high)
- **Where:** `internal/probe.go:45-57`, `internal/run.go:482-485`
- **Expected:** failures below `failureThreshold` (default 20) have no effect.
- **Observed:** one failure resets `successes`; the next success reaches the threshold (default 1) again and calls `readyFunc(true)`.
  `queueChildren` raises `gen`, so `fresh` is true and main cancels and re-runs each child.
- **Input:** probe results ok, fail, ok on a service with a dependant.
- **Evidence:** `Ready_flap_FALSE`: child `runs=2`.

### A9. A stalled service that is still starting counts as ready (medium)
- **Where:** `internal/task_node.go:53-63`, `internal/verified/phase/phase.go:10-11`, `internal/run.go:305-308`
- **Expected:** a `starting` service blocks its children.
- **Observed:** after 30 s without output `starting` becomes `stalled`, and a stalled service does not block. A child event from another
  parent then starts the child. Main also counts the service as up ("all requested tasks are running").
- **Input:** child depends on silent service P (ready after 60 s) and job J (done after 40 s). The child starts at 40 s.
- **Evidence:** `Ready_stall_FALSE`: Begin, MarkStalled, JobDone, child runs.

### A10. Kit can exit while a requested job is running again (medium)
- **Where:** `internal/run.go:225-231, 311-324`
- **Expected:** kit waits until all requested tasks are complete.
- **Observed:** `pendingTasks` only shrinks. Job A succeeds and is removed; a watch event re-runs it; job B finishes; the map is empty,
  so kit cancels A mid-run, logs "all requested tasks completed", and runs `onSuccess`. For the same reason
  `remainingTasks` never regains a task that went down.
- **Input:** `kit A B`, A has `watch`; change A's source while B is still running.
- **Evidence:** `Exit_FALSE`.

### A11. A cancelled semaphore wait is reported as a task failure (high)
- **Where:** `internal/run.go:462-465`
- **Expected:** cancelled waits end as `cancelled`, as at line 552.
- **Observed:** `Acquire` returns `context.Canceled` and the phase is set to `failed`. (a) On Ctrl-C kit returns `failed tasks: [...]` and
  runs `onFailure`. (b) On a watch re-run of a job (policy `Never`), main can see `failed` before the new run sets `waiting`, and stops all of kit.
- **Input:** `semaphores: {s: 1}`, two jobs with `semaphore: s`; press Ctrl-C, or touch a watched file of the waiting job.
- **Evidence:** `Sema_shutdown_FALSE`, `Sema_exit_FALSE`.

### A12. A task with two parents can still run twice (medium)
- **Where:** `internal/run.go:560` vs `432` (also `444-445`, `484-485`, `498-499`); `internal/dispatch.go:16`
- **Expected:** one run per set of parent runs (the stated purpose of `dispatches`).
- **Observed:** `succeeded` is visible before `gen` rises. Main can start the child on A's event with B's old gen; B's own event then looks fresh,
  and the running child is cancelled and restarted.
- **Input:** C depends on A and B, which finish at nearly the same time.
- **Evidence:** `Diamond_FALSE` (9 states, `runs=2`). Holds if phase and gen change in one step.

### A13. Job with `restartPolicy: Always`: children wait 3 s and can miss their start (medium)
- **Where:** `internal/run.go:576-579`
- **Expected:** children are queued on success ("the children ... do not wait", line 562).
- **Observed:** `restart()` blocks for 3 s and sends the parent's own event first. The parent's next run can set `waiting` before main
  handles the child event, which is then dropped as blocked. The delay is certain; the miss needs a race on each cycle.
- **Input:** `p: {sh: "true", restartPolicy: Always}`, `c: {dependencies: [p]}`.
- **Evidence:** `Always_FALSE`: a loop in which the child never starts.

### A14. Kubernetes: cancel during the wait for deletion never ends (high)
- **Where:** `internal/proc/kubernetes.go:242-248`
- **Expected:** `Run` returns on cancel.
- **Observed:** with a cancelled context `Get` returns a context error, not NotFound, so the loop runs for ever and `wg.Wait()` hangs.
  Any other permanent error does the same.
- **Input:** a changed manifest whose object has a slow finalizer; Ctrl-C while it is deleted.
- **Evidence:** `Loops_k8s_FALSE`.

### A15. `/events` hangs with more than 100 tasks (medium)
- **Where:** `internal/server.go:72-78`
- **Observed:** the handler puts every node in a channel of capacity 100 before anything reads it, so node 101 blocks it for ever. The UI gets no events.
  Expected: all nodes are streamed.
- **Input:** a run with 101 tasks; `GET /events`.
- **Evidence:** `Loops_stream_FALSE` (scaled to 4 nodes, capacity 3).

### A16. File watching stops after the first watcher error (medium)
- **Where:** `internal/run.go:160-185` (never reads `watcher.Errors`)
- **Observed:** fsnotify's `sendError` blocks until `Errors` is read or the watcher closes (`backend_inotify.go:177-183`).
  After one inotify queue overflow (line 435) the reader is stuck and later changes are missed. Expected: later changes still cause a re-run.
- **Input:** a burst such as a large `git checkout` in a watched tree that overflows the queue, then any edit.
- **Evidence:** `Loops_watch_FALSE`.

## B. Confirmed by reading only (not modelled)

| # | Where | Input | Expected | Observed |
|---|---|---|---|---|
| B1 | `types/task.go:179-187` | `watch: src`, `targets: out`; edit `src/a.c` | task runs | Only the directory's own mtime is read, and an edit does not change it. `Skip()` is true, so the build is stale |
| B2 | `run.go:538` | `log: /dev/null` (documented at `task.go:41`) | output is dropped | `fsync` on `/dev/null` gives EINVAL (checked with Python). The writer fails, so a task that prints anything fails |
| B3 | `proc/container.go:46-47, 78-79` | change workflow `env`, an env file, `volumes`, or the Dockerfile | container is recreated | The hash covers only the `Task`, so the old container is reused |
| B4 | `proc/container.go:166, 206` | `tty: true` | output shown | A TTY stream is not multiplexed; `StdCopy` fails with "Unrecognized input header" and output is lost |
| B5 | `probe.go:42`, `types/task.go:17` | `readinessProbe: {periodSeconds: 5}` | validation error | `Validate` accepts it, then the probe goroutine panics and kit crashes |
| B6 | `proc/kubernetes.go:139-155` | manifest ending in `\n---\n` | empty document ignored | Empty `apiVersion`: "groupVersion shouldn't be empty", so the task fails |
| B7 | `proc/kubernetes.go:188-203` | Deployment with no `matchLabels` or template labels | an error | `NestedMap` returns nil; the write to a nil map panics and kit crashes |
| B8 | `server.go:119-149` | open `/logs/x`, then the task restarts | new log is shown | `os.Create` truncates the file but the reader keeps its old offset, so nothing shows until the file grows past it |
| B9 | `log_writer.go:25-32` | `printf error; exit 1` | text on the terminal | Text with no final newline stays in the buffer (the log file has it) |
| B10 | `run.go:333`, `types/ports.go:33` | `ports: 8080` | `http://localhost:8080` | Prints `http://localhost:0`: uses `HostPort`, not `GetHostPort()` |
| B11 | `types/ports.go:31-33` | `ports: 70000` | an error | Truncated by `uint16` to 4464 |
| B12 | `probe.go:27` | any TCP probe | connection closed | The connection is dropped without `Close`; it stays open until garbage collection |

## C. Hypotheses and unclear intent

1. `run.go:305-314`: a requested service with `restartPolicy: Never` or `OnFailure` leaves `pendingTasks` once it is *running*, so kit
   exits and stops it as soon as it is ready. The code does this; whether it is intended is unclear.
2. `run.go:451-456`: the mutex wait ignores cancel. A cancelled service without ports can get the mutex, be set to `running` and queue its children.
3. `probe.go:20-57`: the context is not checked between the dial and the callback, so a probe of an old run may change the phase of the new run.
4. `types/envfile.go:12`: `Envfile` is a new type and does not inherit `Strings.UnmarshalJSON`, so `envfile: .env` (a string) is rejected, unlike the other list fields.
5. `run.go:75-78`: env files are read before any task starts, so a file generated by a dependency makes kit fail. This may be intended.
6. `types/envfile.go:51`: an edit with the same size and mtime returns old values.
7. `run.go:166-183`: only Write and Create are handled. An editor that saves by rename may end the watch on a single watched file.
8. `run.go:174-176`: directories created quickly inside a new directory may not be watched.
9. `run.go:578`, `run.go:572`: the mutex and semaphore are held during the 3 s restart delay.
10. `server.go:171-173`: a UI port already in use panics, which may leave started process groups running.
11. `types/probe.go:84-87`: `period=500ms` becomes 0 and then the 5 s default; bad values are ignored silently.
12. `run.go:579`: a service that is ready and later exits with 0 queues its children a second time.

## Limits

- The models are abstractions, one defect each; there is no model of the whole engine, so absence of other defects is not shown.
- Models are bounded: 2 parents, 1 re-run, 3-4 probes.
- Docker and Kubernetes server behaviour was not modelled, apart from A14.

## Commands run

Paths are relative to this directory unless absolute. The tool harness stored three oversized `cat` outputs outside this directory by itself; these were not opened.

1. `cat TASK.md && ls -laR . | head -80`
2. `cat -n` of all `.go` files in `internal/`, `internal/types`, `internal/util`, `internal/proc`, `internal/verified` (in `for` loops, run a second time in smaller parts; `run.go` with the file reader); `find verified -type f | xargs wc`
3. `ls -la /opt/vb2-tools/tla2tools.jar; java -version`
4. `grep -nE '^go |toolchain|fsnotify|docker/docker |x/sync' go.mod`
5. `ls -d /usr/local/go /usr/lib/go* /root/go/pkg/mod /root/go/pkg/mod/github.com/fsnotify/* /root/go/pkg/mod/golang.org/toolchain*; cat /usr/local/go/VERSION`
6. `grep -n` for `interfaceEqual`, `watchCtx`, `Wait`, `awaitGoroutines` in `/usr/local/go/src/os/exec/exec.go`
7. `grep` in the module cache: `sendError`, `Overflow` (fsnotify); `Unrecognized` (docker `stdcopy.go`); `TTY|multiplexed` (docker `container_logs.go`); `Acquire` (x/sync `semaphore.go`); `ServerResourcesForGroupVersion` (client-go `discovery_client.go`)
8. `python3 -c "import os; f=os.open('/dev/null',os.O_WRONLY); os.fsync(f)"` (with try/except): `[Errno 22] Invalid argument`
9. `mkdir -p tla/tmp`; here-documents that wrote `tla/*.tla` and `tla/run.sh`
10. `bash run.sh | tee out-summary.txt`; then `bash run.sh > out-summary.txt` twice, after fixing my own model syntax errors. For each check it runs
    `java -XX:-UsePerfData -XX:+UseParallelGC -Djava.io.tmpdir=$PWD/tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -deadlock -metadir tmp/<label> -config cfg/<label>.cfg <Module>.tla`
11. A `python3` script and `sed -i` edits on `tla/*.tla` (parentheses around `IF`, `=<<` to `= <<`, one extra parameter in `Ready.tla`)
12. `grep`, `cut`, `head`, `awk`, `tr`, `sed` on `tla/out/*.log`, `tla/out-summary.txt` and `tla/*.tla` to read results; `rm -rf tla/tmp/*`
13. A here-document that wrote `REPORT.md`; `find . -newer TASK.md -type f -not -path './tla/*'`; `grep -c` on `tla/out-summary.txt`; `ls tla`
