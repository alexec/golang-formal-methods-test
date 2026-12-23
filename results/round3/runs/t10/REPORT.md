# Audit of the workflow engine in `internal/`

**Method.** Manual code review only. Nothing was compiled, run or tested. "Confirmed" means that the
whole path can be traced in the source, with library behaviour checked in the Go toolchain or
module-cache source where cited. It does not mean the defect was reproduced. Findings marked
*(race)* need the stated interleaving. Findings that depend on Linux kernel or Docker daemon
behaviour not visible in the source say so. No production file was changed and no tests were added.

Severity: **H** = wrong results, hang or data loss in ordinary use; **M** = wrong in a plausible
configuration; **L** = minor or narrow.

## Summary of confirmed findings

| # | Sev | Location | Defect |
|---|---|---|---|
| 1 | H | types/task_type.go:16, named_task.go:4 | Legacy task arrays lose every task name and collapse to one task |
| 2 | H | run.go:361-377 | File change while a parent is blocked disables the task's watch for good |
| 3 | H | run.go:477-482, 490-493, 556-559 | Probe failure ends as "cancelled": no restart, no failure reported |
| 4 | H | probe.go:45-54, run.go:486-489 | One transient readiness failure restarts all children |
| 5 | H | task_node.go:57-67, phase.go:10 | A service that is not ready unblocks children once it stalls |
| 6 | H | run.go:564-584 | Child runs twice when a parent has an `onSuccess` hook |
| 7 | H | proc/host.go:35 | Host processes get SIGKILL at once; no grace period |
| 8 | H | proc/container.go:46-47, 78-79 | Changed Dockerfile sources or spec env never reach an existing container |
| 9 | H | proc/container.go:62-71 | Force-removes a container that kit did not create |
| 10 | H | proc/kubernetes.go:242-248 | Delete-wait loop ignores cancellation: shutdown hangs |
| 11 | H | run.go:538-544 | `log: /dev/null` makes a task with output fail |
| 12 | M | run.go:108-139, 161 | `watch: .` makes a task re-trigger itself through its own log |
| 13 | M | types/task.go:179-187 | Edits below a watched directory are wrongly skipped |
| 14 | M | run.go:143-182 | Watch on a single file is lost after an atomic save |
| 15 | M | run.go:466-468 | Cancelling a semaphore wait is reported as "failed" |
| 16 | M | run.go:303-322 | A ready service with policy `Never`/`OnFailure` makes kit exit |
| 17 | M | probe.go:30 | HTTP probe has no timeout: a hung service stays "alive" |
| 18 | M | probe.go:25-57, run.go:486-513 | *(race)* Late probe result overwrites the final phase; no restart |
| 19 | M | proc/container.go:190-195, 256-278 | *(race)* Old run's stop kills the new run's container |
| 20 | M | proc/container.go:94, 141 | Build and pull errors in the response stream are ignored |
| 21 | M | proc/container.go:97 | `IfNotPresent` always pulls |
| 22 | M | proc/kubernetes.go:188-203 | Nil-map panic for a workload without `matchLabels` or template labels |
| 23 | M | types/ports.go:34-37 | `ports: null` creates port 0; integers wrap modulo 65536 |
| 24 | M | types/ports.go:54-55 | Marshalling reorders the live ports, which changes the readiness port |
| 25 | M | probe.go:41-42 | Probe without an action panics the whole process |
| 26 | M | proc/host.go:56-62 | Process-group kill is not awaited: descendants can outlive kit |
| 27 | M | run.go:510-518 | Stale back-off timer re-runs a task that has since succeeded |
| 28 | M | run.go:459, 471, 571-572 | Mutex and semaphore are held during lifecycle hooks |
| 29 | M | run.go:581-584 | A service that exits 0 starts its children while it is down |
| 30 | M | proc/kubernetes.go:139-155 | An empty YAML document fails the task |
| 31 | M | types/task.go:153, run.go:122 | Container `workingDir` is used as a host path |
| 32 | L | see section | Smaller confirmed defects (a-n) |

---

## Confirmed findings

### 1. Legacy task arrays lose all names (H)
`internal/types/task_type.go:16`, `named_task.go:4-8`, `tasks.go:10-17`
- **Input:** `{"tasks":[{"name":"build","sh":"make"},{"name":"test","sh":"make test"}]}`
- **Expected:** tasks `build` and `test`.
- **Observed:** a map with one entry, key `""`, holding the last task. Asking for `test` gives
  `task "test" not found in workflow`.
- **Evidence:** `NamedTask` embeds `Task`, so `(*Task).UnmarshalJSON` is promoted and `*NamedTask`
  is itself a `json.Unmarshaler`. The decoder calls the promoted method, which fills only the
  embedded `Task`. `NamedTask.Name` is never set, and `tasks.go:16` stores every task under `""`.

### 2. A file change while a parent is blocked disables the watch permanently (H)
`internal/run.go:165-167, 178-180, 361-377`
- **Schedule:** `test` has `dependencies: [build]` and `watch: [src]`. While `build` is running, edit
  a file in `src`. Let `build` finish, then edit again.
- **Expected:** the second edit re-runs `test`.
- **Observed:** `test` never reacts to a file change again.
- **Evidence:** the watcher does `changed.CompareAndSwap(false, true)` and queues an event. The main
  loop finds `build` blocking and does `continue` at line 362, before `changed.Store(false)` at 376.
  The later run comes from a `childEvent`, a branch that does not clear the flag. Every later CAS
  fails. Only another plain event (a restart) would clear it, and a job with policy `Never` has none.

### 3. Probe failure ends as "cancelled" (H)
`internal/run.go:477-482, 490-493, 556-559`
- **Input:** a service (default policy `Always`) with a `livenessProbe` that reaches its failure
  threshold.
- **Expected:** a restart. `types/probe.go:11` says "it will be restarted if not" alive.
- **Observed:** the callback sets `failed` and calls the run's `cancel()`. `p.Run` returns, line 556
  sees `context.Canceled`, sets `cancelled` and returns before `restart()`. The service stays down.
- **Policy `Never`:** `failed` is overwritten by `cancelled`. If the main loop saw `failed` first, kit
  exits, but `failures` (line 261) is empty: it returns nil and skips `onFailure`. If it did not,
  kit keeps waiting. The readiness failure path is the same.

### 4. One transient readiness failure restarts all children (H)
`internal/probe.go:45-54`, `internal/run.go:486-489`
- **Schedule:** service `db` is ready and child `migrate` has started. One probe of `db` fails, the
  next succeeds. The default `failureThreshold` is 20.
- **Expected:** no effect; the failure threshold was not reached.
- **Observed:** `migrate` is cancelled if running, and run again even if it had succeeded.
- **Evidence:** a failure sets `successes = 0`. The next success makes `successes == 1`, the default
  threshold, so `callback(true)` fires again. It calls `queueChildren`, which increments `gen`;
  `dispatches.fresh` is then true and lines 383-395 cancel and restart the child. The loop does not
  remember that it already reported "ready".

### 5. A stalled service that never became ready unblocks its children (H)
`internal/task_node.go:57-67`, `internal/verified/phase/phase.go:10-11`, `internal/run.go:303-306`
- **Schedule:** `app` depends on service `db` (with a port) and job `seed`. `db` prints nothing and
  needs 60 s to open its port. `seed` finishes at 40 s.
- **Expected:** `app` waits until `db` is ready.
- **Observed:** at 30 s `db` moves from `starting` to `stalled`. At 40 s `seed` queues `app`, and
  `Blocked("stalled", false)` is false, so `app` starts. When `db` becomes ready, `app` is cancelled
  and started again.
- **Evidence:** `markStalled` accepts `starting` as well as `running`, but `Blocked` assumes a
  stalled service was up. Lines 303-306 make the same assumption, so kit can also announce "all
  requested tasks are running", or exit under finding 16, before the service is ready.

### 6. A child runs twice when a parent has an `onSuccess` hook (H)
`internal/run.go:564-584`
- **Schedule:** `deploy` depends on jobs `a` and `b`. `a` succeeds at t=1 and has a 10 s `onSuccess`
  hook. `b` succeeds at t=2.
- **Expected:** `deploy` runs once for this pair of parent runs, the stated purpose of `fresh`.
- **Observed:** it starts at t=2 and again at t=11, cancelling the first run if still active.
- **Evidence:** `succeeded` is published at 564, but `gen` is incremented only by `queueChildren` at
  584, after the hook. At t=2 `a` does not block, and `{a:0, b:1}` is recorded. At t=11 `a` has gen
  1 > 0, so the event is "fresh". Without a hook the same window exists but is very short.
  (If `deploy` is the only requested task and finishes before t=11, kit exits first.)

### 7. Host processes are killed without a grace period (H)
`internal/proc/host.go:35, 56-61, 65-81`
- **Input:** `command: [./server]` that flushes state on SIGTERM, `terminationGracePeriodSeconds: 30`,
  then Ctrl-C or a watch re-run.
- **Expected:** SIGTERM, up to 30 s, then SIGKILL.
- **Observed:** the group gets SIGTERM and the leader gets SIGKILL at about the same moment.
- **Evidence:** the command is built with `exec.CommandContext` on the same context. Its default
  `Cancel` is `cmd.Process.Kill()` (Go `os/exec/exec.go:501-503`), and `cmd.Cancel` is not
  overridden. The grace period in `stop` therefore applies only to other group members.

### 8. An existing container hides source and environment changes (H)
`internal/proc/container.go:46-47, 62-79, 162-187`
- **Input:** `image: ./app` (a directory with a Dockerfile), `watch: app`. Run once, edit
  `app/main.go`.
- **Expected:** the image is rebuilt and the new code runs.
- **Observed:** "container already exists, skipping build/pull", then the old container is started.
- **Evidence:** the hash covers only the JSON of `Task`. It omits the build context, `spec.env`,
  envfile contents and volume host paths. `stop` stops but does not remove the container, so the next
  run finds the same hash. `ContainerCreate` then conflicts, `ignoreConflict` hides that, and the old
  container is started. A changed `spec.env` or `.env` value is ignored the same way.

### 9. Kit force-removes a container it did not create (H, data loss)
`internal/proc/container.go:62-71, 287-299`
- **Input:** the user has a container named `postgres`, made with `docker run --name postgres`. The
  workflow has a container task named `postgres`.
- **Expected:** a name-conflict error.
- **Observed:** the user's container, running or not, is removed with `Force: true`, along with data
  in its writable layer.
- **Evidence:** `getContainer` matches by name only. A foreign container has no `kit.hash` label, so
  `existingHash` is `""` and differs from the expected hash. Nothing checks that the label exists.

### 10. The Kubernetes delete-wait loop ignores cancellation (H)
`internal/proc/kubernetes.go:242-248`
- **Schedule:** a manifest changed, so the old resource is deleted; it has a finalizer or terminates
  slowly. Press Ctrl-C during the wait.
- **Expected:** the task stops.
- **Observed:** kit hangs until it is killed.
- **Evidence:** the loop exits only on `IsNotFound`. With `ctx` cancelled, `Get(ctx, …)` returns a
  context error every time. `Run` never returns, so `wg.Wait()` at `run.go:246` never returns. Any
  other persistent error (forbidden, network) also loops for ever.

### 11. `log: /dev/null` makes a task with output fail (H)
`internal/run.go:520-549`
- **Input:** `{"log":"/dev/null","sh":"echo hello"}`. The `Log` field comment recommends `/dev/null`
  (`types/task.go:41`).
- **Expected:** output is discarded and the task succeeds.
- **Observed:** the task fails with `sync /dev/null: invalid argument`.
- **Evidence:** the writer calls `file.Sync()` after each write and returns its error.
  `os.File.Sync` passes the `fsync` error through (`os/file_posix.go`). The os/exec copy goroutine
  returns that error, which `cmd.Wait` reports when the process itself exited 0. That `fsync` gives
  EINVAL on `/dev/null` is Linux kernel behaviour, known but not executed here. The same applies to
  `/dev/stdout` when it is a terminal or pipe.

### 12. `watch: .` makes a task re-trigger itself (M)
`internal/run.go:75, 108-139, 161-168, 538`
- **Input:** `{"watch":".","sh":"echo hi"}` with no `log` and no `workingDir`, in a workflow that stays
  up, for example beside a service.
- **Expected:** a run only when sources change.
- **Observed:** an endless loop, about 100 ms after each run's last output.
- **Evidence:** `logs/` is created before the recursive walk, so it is watched. Each output line
  writes `logs/<task>.log`, which raises a Write event and queues the task. There is no exclusion.

### 13. Edits below a watched directory are skipped (M)
`internal/types/task.go:179-201`, `internal/run.go:127-139, 447`
- **Input:** `watch: src`, `targets: bin/app`, with `bin/app` newer than the directory `src`. Edit the
  existing file `src/main.go` in place.
- **Expected:** a rebuild. `run.go` explicitly watches directories recursively.
- **Observed:** the watcher queues the task, then `Skip()` returns true and it is marked `skipped`.
- **Evidence:** `Skip` stats only the listed path. Changing a file's contents does not change its
  parent directory's mtime, so `youngestSource` stays old.

### 14. A watch on a single file is lost after an atomic save (M)
`internal/run.go:143-148, 159-183`
- **Schedule:** `watch: config.yaml`. An editor writes a temporary file and renames it over
  `config.yaml`. Later edits follow.
- **Expected:** each save re-runs the task.
- **Observed:** no re-run for this save or any later one.
- **Evidence:** the watch belongs to the old inode. fsnotify maps the resulting inotify events to
  `Chmod`/`Remove`/`Rename` (`backend_inotify.go:488-505`) and drops the watch on `IN_DELETE_SELF` or
  `IN_MOVE_SELF` (448-455). The loop handles only `Write` and `Create`, and never adds the path again.

### 15. Cancelling a semaphore wait is reported as "failed" (M)
`internal/run.go:466-468`
- **Schedule:** `semaphores: {s: 1}`; `a` and `b` both use `s`. Press Ctrl-C while `b` waits.
- **Expected:** `b` is cancelled and the interrupt exits cleanly.
- **Observed:** `failed tasks: [b]`, an error return, and the graph `onFailure` hook runs.
- **Evidence:** `Acquire` returns `ctx.Err()` on cancellation, and line 467 always sets `failed`. The
  `context.Canceled` test exists only after `p.Run`.
- **Second schedule *(race)*:** if `b` is a job (policy `Never`) and a watched file changes while it
  waits, the old run briefly sets `failed`. If the main loop reads that before the new run sets
  `waiting`, lines 292-294 stop the whole workflow.

### 16. A ready service with policy `Never` or `OnFailure` makes kit exit (M)
`internal/run.go:303-322`
- **Input:** requested task `web`: `ports: "8080"`, `restartPolicy: Never`.
- **Expected:** `web` keeps running; it is just not restarted after it exits.
- **Observed:** when `web` becomes ready, kit logs "exiting because all requested tasks completed and
  none should be restarted" and cancels it.
- **Evidence:** a running service has `isComplete = true`, and any policy other than `Always` removes
  it from `pendingTasks`. The empty map leads to `cancel()`.

### 17. The HTTP probe has no timeout (M)
`internal/probe.go:30`
- **Input:** a liveness probe on a deadlocked server that accepts connections but never responds.
- **Expected:** probe failures that reach the threshold.
- **Observed:** the first such probe blocks indefinitely and no failure is counted.
- **Evidence:** `http.Get` uses `http.DefaultClient`, which is `&Client{}` with no timeout. The run's
  context is not passed either, so cancellation does not release the goroutine.

### 18. *(race)* A late probe result overwrites the final phase (M)
`internal/probe.go:25-57`, `internal/run.go:486-489, 510-518, 561-565`
- **Schedule:** a service answers its readiness probe and crashes at once. The run goroutine sets
  `failed`; then the probe goroutine, still handling the response, calls `callback(true)`.
- **Expected:** the phase stays `failed` and the service restarts after 3 s.
- **Observed:** the phase becomes `running`. The timer at 513 requires `failed` or `succeeded`, so
  there is no restart, and children are queued against a dead service.
- **Evidence:** `probeLoop` checks `ctx` only before the probe. `setStatus` has no check of run
  identity or terminal phase. The run's context is also not cancelled until the goroutine returns, so
  probes continue through a whole lifecycle hook, which widens the window.

### 19. *(race)* The old run's stop kills the new run's container (M)
`internal/proc/container.go:190-195, 256-278`, `internal/run.go:383, 571`
- **Schedule:** a container task exits and its hook is running; the task lock was released at
  `run.go:571`. A watched file changes. `doCancel` wakes the old stop goroutine while the new run gets
  the lock. The new run calls `ContainerStart`, then the old goroutine reaches `ContainerStop`.
- **Expected:** the old run stops only its own execution.
- **Observed:** the new container is stopped, and its exit is treated as that run's result.
- **Evidence:** `stop` looks the container up by name, not by run. Both runs normally share one
  container (finding 8), so even an ID would not separate them.

### 20. Errors inside the build and pull streams are ignored (M)
`internal/proc/container.go:88-96, 135-146`
- **Input:** `image: ./app` whose image was built before. Break a `RUN` step and change the task
  config so that the container is recreated.
- **Expected:** `failed to build image`.
- **Observed:** the error JSON is copied to the log, then a container is created from the previous
  image tagged with the task name.
- **Evidence:** the client returns the response body unparsed. The Docker API sends step failures as
  `errorDetail` messages after HTTP 200 (API behaviour, not executed here). `io.Copy` returns nil for
  them and the stream is never decoded. Failed pulls with an older local image behave the same way.

### 21. `imagePullPolicy: IfNotPresent` always pulls (M)
`internal/proc/container.go:97`
- **Input:** `image: myapp:dev` that exists only locally, `imagePullPolicy: IfNotPresent`.
- **Expected:** the local image is used.
- **Observed:** a pull is attempted and its failure fails the task.
- **Evidence:** the only test is `!= "Never"`; no code looks for a local image. `types/task.go:45`
  lists `IfNotPresent` as supported.

### 22. Nil-map panic for workloads without labels (M)
`internal/proc/kubernetes.go:188-203`
- **Input:** a Deployment that uses only `spec.selector.matchExpressions`, or has no template labels.
- **Expected:** labels are added, or an API validation error.
- **Observed:** `assignment to entry in nil map` panics and ends kit, leaving other tasks' processes
  unmanaged.
- **Evidence:** `NestedMap` returns `nil, false, nil` when the field is absent
  (`unstructured/helpers.go:184-188`). The `found` result is discarded and the map is written at 192
  or 203. No `recover` covers this goroutine.

### 23. Port decoding accepts null and wraps integers (M)
`internal/types/ports.go:34-37`
- **Input A:** `{"sh":"make","ports":null}`, which is what a blank `ports:` in YAML becomes.
  **Expected:** no ports, a job. **Observed:** `[{0 0}]`; the task becomes a service whose readiness
  probe dials port 0. The JSON decoder calls `UnmarshalJSON` for a null in a named slice field, and
  unmarshalling `null` into an `int` returns no error.
- **Input B:** `ports: 70000` gives port 4464 and `ports: -1` gives 65535. **Expected:** an error, as
  for the string `"70000"`. `uint16(i)` has no range check.

### 24. Marshalling reorders the live ports (M)
`internal/types/ports.go:54-55`, `types/task.go:112-113`
- **Input:** `ports: ["9090", "8080"]` on a service with no explicit readiness probe. Start it, then let
  it restart.
- **Expected:** readiness always uses the first configured port, 9090.
- **Observed:** after the first `/dag` or `/events` response, or the hash in `container.Run`, the
  order is 8080, 9090. Later runs probe 8080.
- **Evidence:** `sort.Stable(p)` sorts the backing array shared with `node.Task.Ports`. It is also a
  data race: `TaskNode.MarshalJSON` holds only a read lock, so two requests can sort at once while
  task goroutines read the ports without a lock.

### 25. A probe without an action panics the whole process (M)
`internal/probe.go:41-42`, `types/task.go:17-33, 109-111`
- **Input:** `{"ports":"8080","readinessProbe":{"initialDelaySeconds":10},"sh":"./server"}`
- **Expected:** a validation error, or the default TCP check with the given delay.
- **Observed:** after 10 s, `panic: probe not supported` ends kit. Host tasks have their own process
  groups and are left running.
- **Evidence:** `Validate` does not check probes, and `GetReadinessProbe` returns the incomplete one.

### 26. The process-group kill is not awaited (M)
`internal/proc/host.go:56-62, 75-76`
- **Input:** `sh: "(trap '' TERM; exec sleep 1000) >/dev/null 2>&1 & wait"`, then Ctrl-C.
- **Expected:** the background process is killed after the grace period.
- **Observed:** it survives if kit exits first.
- **Evidence:** the leader is killed at once (finding 7) and the child does not hold the output pipes,
  so `cmd.Wait` returns. Nothing waits for the goroutine that sleeps before the group SIGKILL, so the
  run ends and `RunSubgraph` can return within the grace period.

### 27. A stale back-off timer re-runs a succeeded task (M)
`internal/run.go:510-518`
- **Schedule:** a job with `restartPolicy: OnFailure` and a `watch`, beside a service. Run 1 fails at
  t=0. A file is saved at t=1 and run 2 succeeds at t=2.
- **Expected:** no further run.
- **Observed:** at t=3 run 1's timer sees `succeeded` and starts run 3, which also re-runs children.
- **Evidence:** the timer is not cancelled by a newer run and compares only the phase, not the run.

### 28. Mutex and semaphore are held during lifecycle hooks (M)
`internal/run.go:459, 471, 569-572`
- **Input:** `a` and `b` share `mutex: m`; `a` has a 60 s `onSuccess` hook.
- **Expected:** `b` starts when `a`'s process ends. The comment at 569 says a hook must not hold up
  the next run.
- **Observed:** `b` waits 60 s more. A new run of `a` also waits at line 457.
- **Evidence:** `unlock()` releases only `node.mu`. `mu.Unlock` and `sema.Release` are deferred to the
  end of the goroutine, after the hook.

### 29. A service that exits 0 starts its children while it is down (M)
`internal/run.go:563-584`, `phase.go:12`
- **Schedule:** service `db` (policy `Always`) is ready and `app` is running. `db` exits with code 0.
- **Expected:** `app` is not started until `db` is ready again.
- **Observed:** `db` becomes `succeeded`; line 584 queues `app` with a new gen, so `app` is cancelled
  and started with `db` down. When `db` is ready again, `app` is restarted once more.
- **Evidence:** `queueChildren` runs after any clean exit regardless of task type, and `Blocked`
  treats `succeeded` as not blocking.

### 30. An empty YAML document fails the task (M)
`internal/proc/kubernetes.go:139-155`
- **Input:** a manifest file with a comment-only document between two `---` lines.
- **Expected:** it is ignored, as `kubectl` does.
- **Observed:** `failed to get server resources: groupVersion shouldn't be empty`.
- **Evidence:** the document unmarshals to a nil map, `GetAPIVersion()` is `""`, and
  `discovery_client.go:331-332` rejects it. Nil documents are not filtered.

### 31. A container's `workingDir` is used as a host path (M)
`internal/types/task.go:153, 180, 191`, `internal/run.go:122`
- **Input:** `image: node`, `workingDir: /app`, `envfile: [.env]`, `watch: src`.
- **Expected:** host files `.env` and `src` in the project. `workingDir` is documented as "in the
  container or on the host".
- **Observed:** kit opens `/app/.env` and stats `/app/src` on the host, and normally fails to start.
- **Evidence:** all four sites join `WorkingDir` without testing `Image`.

### 32. Smaller confirmed defects (L)

| | Location | Input or schedule | Expected | Observed and evidence |
|---|---|---|---|---|
| a | run.go:331 | `ports: 8080` (integer), or an object with only `containerPort` | `http://localhost:8080` | Prints `http://localhost:0`; uses `HostPort`, not `GetHostPort()` |
| b | probe.go:27 | TCP probe, repeated | connection closed | The `net.Dial` result is dropped. Sockets stay open until garbage collection; a server that handles one connection at a time can block on them |
| c | types/envfile.go:10 | `envfile: .env` | accepted like other `Strings` fields | JSON type error; `type Envfile Strings` does not inherit `UnmarshalJSON` |
| d | types/probe.go:84-87 | `tcp://localhost:80?period=500ms` | 500 ms | Truncates to 0, which means the 5 s default. Invalid durations and thresholds are ignored silently |
| e | types/probe.go:72-76 | `http://localhost:80/health?full=1` | query is sent | Only `u.Path` is kept; the query is dropped |
| f | types/strings.go:28-36 | `command: "echo  hi"`; or a two-line string | two words; both lines or an error | The CSV reader yields an empty middle argument; only the first line is read, the rest is dropped |
| g | log_writer.go:19-35 | `sh: "printf done"` | `done` on the console | Text after the last newline stays in the buffer; there is no flush. The log file does have it |
| h | server.go:72-77 | more than 100 tasks, open the UI | live status | `/events` blocks while filling a 100-slot channel that has no reader yet |
| i | server.go:119-148 | follow `/logs/x`, then `x` restarts | new output is shown | `os.Create` truncates the file but the reader keeps its old offset, so output is missing until the file outgrows it |
| j | server.go:120-134 | a log line over 64 KiB | line is shown | `bufio.Scanner` returns `ErrTooLong` and the stream ends |
| k | server.go:171-173 | UI port already in use | an error and orderly shutdown | `panic` in a goroutine; host processes already started are orphaned |
| l | run.go:75, 109, 520 | a task named `api/build` | it runs | `logs/api/` is not created, so `os.Create` fails. This path also returns without `restart()`, even for policy `Always` |
| m | proc/container.go:166, 206 | `tty: true` | container output is logged | TTY logs are a raw stream (`container_logs.go:19-21`), but `StdCopy` expects multiplexed frames and fails with "Unrecognized input header"; output is lost |
| n | proc/kubernetes.go:86-91 | `KUBECONFIG=a.yaml:b.yaml` | files are merged | The whole string is used as one `ExplicitPath`, which does not exist |

---

## Hypotheses (not confirmed)

- **H1. Watch overflow** (run.go:155-184). `watcher.Errors` is never read, and fsnotify sends on it
  unbuffered (`backend_inotify.go:177-183, 434-435`). An inotify queue overflow should therefore stop
  the watcher for good. The overflow itself was not shown to be reachable in normal use.
- **H2. Nested new directories** (run.go:171-174). Only the created directory is added, so
  subdirectories made before the watch is active (`mkdir -p a/b/c`, `git checkout`) may go unwatched.
- **H3. No context check after the mutex wait** (run.go:457-503). A run cancelled while waiting for a
  mutex continues once it gets it. A service without ports then sets `running` and queues children
  before `p.Run` notices the cancellation.
- **H4. PID reuse** (host.go:56-76). After a normal exit, a SIGKILL is still sent to `-pid` after the
  grace period. If the kernel had reused that id for a group, an unrelated group would be killed.
- **H5. Orphan container** (container.go:187-195). If the context is cancelled during
  `ContainerStart`, the daemon may start the container while the client returns an error. The stop
  goroutine is not registered yet, so the container would keep running.
- **H6. Skipped service** (run.go:309-317). A requested service that is in `tasksToSkip` keeps policy
  `Always`, so it never leaves `pendingTasks` and kit does not exit. This may be intended.
- **H7. Port-forward and log-tail guards** (kubernetes.go:306-311, 346-351). `Load` then `Store` is not
  atomic. Two quick pod events could start duplicates, and the losing port-forward's deferred `Delete`
  removes the winner's entry.
- **H8. Manifest order across files** (kubernetes.go:131-148). Sorting is per file. `app.yaml` is
  applied before `namespace.yaml`, which should fail on a fresh cluster if the namespace is new.
- **H9. Unvalidated values.** `type: servce`, `restartPolicy: never`, an unknown hook task, a
  `volumeMount` naming an unknown volume and a semaphore size of 0 all pass `Validate`. The effects
  are wrong behaviour or an endless wait, but validation may be meant to happen elsewhere.

## Limits of this review

- Nothing was executed, so timing windows and daemon or kernel responses were not measured.
- The caller of `RunSubgraph` is not in the supplied tree. Exit codes, signal handling and YAML
  conversion in it could change the visible effect of some findings.
- `index.html` was only searched for its use of the server endpoints.
- The tool harness saved the oversized output of command 4 to a file of its own outside this
  directory. I did not open that file; commands 6 and 7 read the same sources again.

## Commands run

All were read-only. `REPORT.md` was written with the editor's file-write tool, not a shell command.

1. `cd /home/user/w-3f8b2954 && cat TASK.md && ls -laR . | head -100`
2. `cd /home/user/w-3f8b2954/internal && cat -n run.go`
3. `cd /home/user/w-3f8b2954/internal && for f in dag.go dispatch.go func_writer.go log_writer.go probe.go server.go task_node.go terminal.go color.go util/*.go verified/*/*.go; do echo "=== $f"; cat -n $f; done`
4. `cd /home/user/w-3f8b2954/internal && for f in types/*.go; do echo "=== $f"; cat -n $f; done`
5. `cd /home/user/w-3f8b2954/internal && for f in proc/proc.go proc/host.go proc/noop.go proc/container.go; do echo "=== $f"; cat -n $f; done`, and separately
   `cd /home/user/w-3f8b2954/internal && cat -n proc/kubernetes.go; cat ../go.mod | head -40`
6. `cd /home/user/w-3f8b2954/internal/types && for f in env_vars.go envfile.go environ.go host_path.go http_get_action.go lifecycle.go metadata.go named_task.go port.go ports.go probe.go; do echo "=== $f"; cat -n $f; done`
7. `cd /home/user/w-3f8b2954/internal/types && for f in spec.go strings.go task.go task_type.go tasks.go tcp_socket_action.go volume.go volume_mount.go workflow.go workflow_v1.go; do echo "=== $f"; cat -n $f; done`
8. `cd /home/user/w-3f8b2954 && grep -n "EventSource\|/logs/\|/events\|/dag\|phase" internal/index.html | head -60; D=$(go env GOMODCACHE); ls -d $D/github.com/docker/docker@* $D/github.com/fsnotify/* $D/k8s.io/client-go@* $D/sigs.k8s.io/yaml* 2>&1; go env GOROOT`
9. Go toolchain source (one call):
   ```sh
   G=$(go env GOROOT)/src; M=$(go env GOMODCACHE)
   echo "--- exec.CommandContext"; grep -n -A22 "^func CommandContext" $G/os/exec/exec.go
   echo "--- exec writer copy"; grep -n -A32 "^func (c \*Cmd) writerDescriptor" $G/os/exec/exec.go
   echo "--- pid signal"; grep -n -A25 "func (p \*Process) pidSignal" $G/os/exec_unix.go; grep -n -A18 "^func findProcess" $G/os/exec_unix.go
   echo "--- Sync"; grep -n -A12 "^func (f \*File) Sync" $G/os/file_posix.go; grep -n -A10 "^func (fd \*FD) Fsync" $G/internal/poll/fd_fsync_posix.go
   echo "--- json indirect"; grep -n -A55 "^func indirect" $G/encoding/json/decode.go
   echo "--- DefaultClient"; grep -n "^var DefaultClient" $G/net/http/client.go; grep -n -B3 -A12 "Timeout specifies" $G/net/http/client.go | head -30
   ```
10. Module cache source (one call):
    ```sh
    M=$(go env GOMODCACHE); F=$M/github.com/fsnotify/fsnotify@v1.6.1-0.20221221211819-c6f5cfa163ed
    echo "--- fsnotify"; grep -n "func (w \*Watcher) sendE" -A10 $F/backend_inotify.go; grep -n "make(chan" $F/backend_inotify.go; grep -n "OVERFLOW\|DELETE_SELF\|IN_ATTRIB\|MOVE_SELF\|IgnoreLinux\|ErrEventOverflow" $F/backend_inotify.go; grep -n "func (w \*Watcher) newEvent" -A25 $F/backend_inotify.go
    echo "--- discovery"; grep -n "func (d \*DiscoveryClient) ServerResourcesForGroupVersion" -A22 $M/k8s.io/client-go@v0.26.2/discovery/discovery_client.go
    echo "--- NestedMap"; ls -d $M/k8s.io/apimachinery@*; grep -n "^func NestedMap(" -A8 $M/k8s.io/apimachinery@v0.27.4/pkg/apis/meta/v1/unstructured/helpers.go
    D=$M/github.com/docker/docker@v27.5.1+incompatible
    echo "--- docker logs/pull/build"; grep -n -B32 "^func (cli \*Client) ContainerLogs" $D/client/container_logs.go; cat $D/client/image_pull.go | sed -n 14,60p; grep -n -A35 "^func (cli \*Client) ImageBuild(" $D/client/image_build.go | head -40; grep -n "Unrecognized\|nrecognized" -r $D/pkg/stdcopy/stdcopy.go
    echo "--- semaphore"; grep -n "^func (s \*Weighted) Acquire" -A60 $M/golang.org/x/sync@v0.22.0/semaphore/semaphore.go
    echo "--- clientcmd"; grep -n "^func BuildConfigFromFlags" -A18 $M/k8s.io/client-go@v0.26.2/tools/clientcmd/client_config.go
    ```
