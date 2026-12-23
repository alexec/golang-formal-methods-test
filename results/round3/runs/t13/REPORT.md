# Audit report: Go workflow engine (`internal/`)

Technique: manual code review only. Nothing was built, run or tested. "Confirmed" means that the
behaviour follows directly from the code cited (and, where noted, from the library source in the
module cache or GOROOT). It does not mean that it was reproduced. Findings that depend on a race
state the schedule. Production files were not changed, and no tests or models were added.

Severity: H = wrong result, hang or crash in ordinary use; M = needs a specific but realistic
config or schedule; L = minor.

## Summary

| # | Sev | Location | Defect |
|---|---|---|---|
| 1 | H | proc/host.go:35 | Grace period is not honoured: the process gets SIGKILL at once |
| 2 | M | proc/host.go:78-80 | Process group is never SIGKILLed once the leader has exited |
| 3 | H | run.go:459-477, 550-553 | A failed probe never restarts the task; "failed" becomes "cancelled" |
| 4 | H | probe.go:46-54, run.go:468-471 | One transient readiness failure re-runs all dependents |
| 5 | H | run.go:571-574 | `restartPolicy: Always` restarts before queueing children |
| 6 | H | types/task.go:178-187 | `Skip` ignores files inside watched directories |
| 7 | H | types/env_vars.go:35, proc/container.go:46-79 | Changed env values reuse the old container |
| 8 | M | types/strings.go:41-47, proc/container.go:46 | `Strings` marshalling is lossy; changed commands reuse the old container |
| 9 | H | proc/container.go:78-79 | Image is never rebuilt or pulled while a container exists |
| 10 | H | proc/container.go:94, 141 | Build and pull errors in the response stream are ignored |
| 11 | H | proc/kubernetes.go:242-248 | Delete-wait loop ignores cancellation and errors; shutdown hangs |
| 12 | M | types/task.go:204, task_type.go:6 | Documented `type: service` / `job` values are not recognised |
| 13 | M | run.go:303-313 | Service with restartPolicy Never/OnFailure is killed as soon as it is ready |
| 14 | M | task_node.go:56-61, verified/phase/phase.go:10 | Stalling while "starting" unblocks dependents |
| 15 | M | run.go:558-574 | Child runs twice when a parent's onSuccess hook is slow |
| 16 | M | run.go:484-486 | Cancelled semaphore wait is recorded as "failed" |
| 17 | M | run.go:458-478 | Probes start before the process does |
| 18 | M | run.go:458-478, 504-512 | Liveness probe keeps running after exit and cancels the restart |
| 19 | M | probe.go:22-57 | In-flight probe of an old run overwrites the new run's status |
| 20 | M | probe.go:30 | HTTP probe has no timeout; a hung service is never detected |
| 21 | L | probe.go:27 | TCP probe connection is never closed |
| 22 | M | probe.go:41-42, types/task.go:17 | Probe without an action panics the whole program |
| 23 | M | run.go:532-539 | `log: /dev/null` makes any task with output fail |
| 24 | M | run.go:143-181 | Watched single file is lost after an atomic save |
| 25 | L | run.go:155-180 | Watcher errors are not read; one error stops the watcher |
| 26 | M | proc/kubernetes.go:188-203 | nil-map panic on absent `matchLabels` or template labels |
| 27 | M | proc/kubernetes.go:139-155 | Empty YAML document fails the task |
| 28 | L | proc/kubernetes.go:306-310, 346-351 | Check-then-store race in port-forward and log de-duplication |
| 29 | L | proc/kubernetes.go:262-265 | Does not wait for resources to be ready |
| 30 | M | proc/container.go:206 | Output of `tty: true` containers is lost |
| 31 | L | proc/container.go:233, types/ports.go:62 | Second host port for a container port replaces the first |
| 32 | L | proc/container.go:242-252 | Mount of an unknown volume is silently dropped |
| 33 | M | types/task.go:153, run.go:122 | Container `workingDir` is used as a host path |
| 34 | M | types/envfile.go:10 | `envfile: .env` (string form) cannot be parsed |
| 35 | L | types/ports.go:31-34, port.go:31 | Integer ports truncate; integer lists are rejected |
| 36 | L | run.go:331 | Prints `http://localhost:0` |
| 37 | L | types/probe.go:84-87, http_get_action.go:32 | Sub-second durations and URL queries are lost |
| 38 | M | server.go:171-173 | UI port in use panics and orphans child processes |
| 39 | M | server.go:72-77 | `/events` hangs with more than 100 tasks |
| 40 | M | server.go:119-149 | Log tail stops after a task re-run |
| 41 | L | log_writer.go:25-32 | Final line without a newline is lost |

## Confirmed findings

### Process handling

**1. `terminationGracePeriodSeconds` is not honoured for host processes (H)** - `proc/host.go:35`, with 57-88
- Expected: SIGTERM to the group, a wait of up to the grace period, then SIGKILL.
- Observed: the command is made with `exec.CommandContext(ctx, ...)` and `cmd.Cancel` is not
  replaced. When `ctx` is cancelled, os/exec itself calls `Process.Kill()` on the leader, in
  parallel with `h.stop` sending SIGTERM.
- Input: `terminationGracePeriodSeconds: 30`, a task `python server.py` with a SIGTERM handler;
  press Ctrl-C or change a watched file. The handler is cut off or never runs.
- Evidence: GOROOT `os/exec/exec.go:501-503` (`cmd.Cancel = func() error { return cmd.Process.Kill() }`)
  and `watchCtx` at 807-830, which calls it on `ctx.Done()`.

**2. Descendants that ignore SIGTERM survive (M)** - `proc/host.go:78-80`
- Expected: anything left in the process group is SIGKILLed after the grace period.
- Observed: `case <-exited: return nil` skips the group SIGKILL as soon as the *leader* is reaped.
  Finding 1 makes the leader die at once, so this is the usual path.
- Input: `sh: "(trap '' TERM; while :; do sleep 1; done) >/dev/null 2>&1 & wait"`, then cancel. The
  subshell ignores TERM and holds no output pipe, so `Wait` returns, `exited` closes and the
  subshell is left running.
- Limit: if a descendant holds the stdout pipe, `Wait` blocks and the SIGKILL is sent.

**7. Changing an env value reuses the old container (H)** - `types/env_vars.go:35-41`, `proc/container.go:46-79`
- Expected: a changed task definition gives a different hash, so the container is recreated.
- Observed: the hash is taken over `json.Marshal(c.Task)`, and `EnvVars.MarshalJSON` writes every
  value as `"***"`. Only names affect the hash. The later `ContainerCreate` gets a name conflict,
  which `ignoreConflict` drops (line 178), and the old container is started with the old env.
- Input: run with `env: {DB_HOST: a}`, stop, change it to `b`, run again. The container still sees `a`.
- Same cause: spec-level `env`, `envfile` contents and `volumes[].hostPath` are not in the hashed
  value at all, so changes to them are also ignored.

**8. `Strings` is marshalled lossily (M)** - `types/strings.go:41-47`, consumer `proc/container.go:46`
- Expected: distinct lists have distinct JSON that unmarshals to the same list.
- Observed: `strings.Join(p, " ")` with no quoting.
- Input: `command: ["sh","-c","echo a"]` gives `"sh -c echo a"`, which unmarshals to four elements.
  Changing that command to `["sh","-c","echo","a"]` gives the same hash, so finding 7's path
  starts the old container with the old command.

**9. A Dockerfile task is not rebuilt, nor an image pulled, while a container exists (H)** - `proc/container.go:78-79`
- Expected: a changed build context rebuilds the image; `imagePullPolicy: Always` pulls.
- Observed: `id != ""` skips both. Containers are only stopped, not removed (line 276), so one
  always exists after the first run, and the hash does not cover the build context.
- Input: `image: ./app`, `watch: ./app`; run, then edit `app/main.go`. The task re-runs, logs
  "container already exists, skipping build/pull" and starts the old code.

**10. Failed image builds and pulls are treated as successful (H)** - `proc/container.go:94` and `141`
- Expected: the task fails with the build or pull error.
- Observed: the stream is only copied to stdout. Docker reports errors that occur after the
  response starts as `{"errorDetail":...}` messages inside an HTTP 200 stream, so `io.Copy`
  returns nil. The client returns the body unparsed (module cache `client/image_build.go`).
- Input: no existing container, an older image already tagged with the task name, and a Dockerfile
  with `RUN false`. The build fails and the old image is run. With no older image, the user gets
  a "no such image" create error instead of the build error.

**30. Output of `tty: true` containers is lost (M)** - `proc/container.go:206`
- Expected: container output reaches the task log.
- Observed: `StdCopy` is used for all containers, but TTY streams are not multiplexed. It returns
  "Unrecognized input header" on the first ordinary byte; the code logs that and discards the rest.
- Input: `image: alpine`, `command: [echo, hello]`, `tty: true`.
- Evidence: module cache `client/container_logs.go:19-25` and `pkg/stdcopy/stdcopy.go:138`.

**31. Only one host port per container port (L)** - `proc/container.go:233`, `types/ports.go:62`
- Input: `ports: ["80:8080", "80:9090"]`. The map entry is assigned, not appended, so only 9090 is
  published. The default readiness probe uses the first port, 8080, and therefore never succeeds.

**32. Unknown volume names are dropped (L)** - `proc/container.go:242-252`
- Input: `volumeMounts: [{name: dta, mountPath: /data}]` with a volume named `data`. No bind is
  made and no error is given, although the field doc says "This must match the name of a volume".

**11. Shutdown hangs while waiting for a Kubernetes delete (H)** - `proc/kubernetes.go:242-248`
- Expected: cancellation or a persistent API error ends the wait.
- Observed: the loop leaves only on `IsNotFound`. After cancellation `Get(ctx)` returns a context
  error every time, so it loops for ever. The task goroutine never reaches `wg.Done()`, and
  `RunSubgraph` blocks in `wg.Wait()` (run.go:246).
- Input: change a manifest whose live object has a finalizer, run, and press Ctrl-C while it is
  terminating. `NotifyContext` also captures later interrupts, so more Ctrl-Cs do not help.

**26. nil-map panic in manifest labelling (M)** - `proc/kubernetes.go:188-192` and `199-203`
- Expected: labels are added, or an error is returned.
- Observed: `NestedMap` returns a nil map with `found == false` and nil error if the field is
  absent. `found` is ignored and `labels[nameLabel] = ...` panics, which ends the whole program.
- Input: a Deployment whose selector uses only `matchExpressions`, or whose template has no labels.
- Evidence: module cache `unstructured/helpers.go:184-188`.

**27. An empty YAML document fails the task (M)** - `proc/kubernetes.go:139-155`
- Input: a file that ends with `\n---\n`, or has a comment-only document. The empty part becomes an
  object with no apiVersion, and discovery returns "groupVersion shouldn't be empty"
  (module cache `discovery_client.go:331-332`). Expected: empty documents are skipped.

**28. Port-forward and log de-duplication is not atomic (L)** - `proc/kubernetes.go:306-311`, `346-351`
- `Load` then `Store` run in separate goroutines. Schedule: two pod updates arrive close together
  (or a Deployment has two replicas); both goroutines pass `Load`; both store. For logs, every line
  appears twice. For ports, the second bind fails and its deferred `Delete` clears the marker of
  the forward that works, so later updates retry and fail again. `LoadOrStore` is needed.

**29. Manifest tasks do not wait for readiness (L)** - `proc/kubernetes.go:262-265`
- The `Manifests` doc (`types/task.go:57`) says the task "will wait for the resources to be ready".
  Without `ports`, `Run` returns nil directly after the create calls.
- Input: a job task applying a Deployment, with a dependent that uses it. The dependent starts
  before any pod is ready.

### Scheduling and lifecycle

**3. A failed probe never leads to a restart (H)** - `run.go:459-464`, `473-474`, `550-553`
- Expected: "A probe to check if the task is alive, it will be restarted if not" (`types/task.go:46`),
  the `onFailure` hook runs, and the failure is reported.
- Observed: the callback sets "failed" and calls `cancel()`. `p.Run` returns, `ctx.Err()` is
  `Canceled`, and the code takes the "normal exit" path: phase "cancelled", return. The restart,
  the hook and the final failure list are all bypassed.
- Input: `web: {command: ..., ports: [...], livenessProbe: http://localhost:8080/healthz}`; the
  endpoint starts returning 500. After 20 failures the process is killed and stays dead. "cancelled"
  is never complete, so kit idles for ever.
- With `restartPolicy: Never`, kit may exit, but by then the phase is "cancelled", so `failures` is
  empty, `RunSubgraph` returns nil and the graph `onFailure` hook does not run.

**4. One failed readiness check re-runs all dependents (H)** - `probe.go:46-54`, `run.go:468-471`
- Expected: a service becomes unready only after `failureThreshold` consecutive failures
  (`types/probe.go:21-23`), so an isolated failure has no effect.
- Observed: any failure resets `successes` to 0. With the default success threshold of 1, the next
  success equals the threshold again and calls `callback(true)`. That calls `queueChildren`, which
  increments `gen`, so `fresh` is true and the main loop cancels and re-runs each child.
- Schedule: service S is ready and child C is running. Probe results: ok, fail, ok. C is killed
  and restarted (or, if it was a finished job, is run again).

**5. `Always` tasks restart before their children are queued (H)** - `run.go:571-574`
- Expected: on success, children are queued straight away.
- Observed: `restart()` first waits 3 s, cancels the run and sends `node.Name`; only then does
  `queueChildren()` run.
- Schedule: job A (`restartPolicy: Always`) -> job B. A succeeds. Nothing happens for 3 s. The queue
  is then `[A, child B]`. The main loop starts A's new run, whose goroutine sets "waiting" as soon
  as it gets the lock. If that precedes the handling of `child B`, B is blocked. This can repeat on
  every cycle, and B may never run.
- Also, if a watch event cancels the run during the 3 s, `restart()` returns and the superseded run
  still calls `queueChildren()`.

**13. A service with `restartPolicy: Never` or `OnFailure` is stopped as soon as it is ready (M)** - `run.go:303-313`
- Expected: kit keeps a requested, running service up.
- Observed: "running" sets `isComplete` for services, and any policy other than `Always` then
  removes the task from `pendingTasks`. When that is empty kit logs "all requested tasks completed"
  and cancels everything.
- Input: `web: {command: ./web, ports: "8080", restartPolicy: Never}`, `kit web`. The first
  successful readiness probe ends the program.

**14. A stalled, not-yet-ready service unblocks its dependents (M)** - `task_node.go:56-61`, `verified/phase/phase.go:10-11`, `run.go:303`
- Expected: a service that has not passed readiness blocks dependents; phase.go's rationale is
  that "a service is up while running".
- Observed: `markStalled` turns "starting" into "stalled", and `Blocked("stalled", false)` is false.
  The main loop also counts it as complete.
- Schedule: C depends on S and J. S has a port, prints nothing and needs 60 s to open it. At 30 s S
  becomes "stalled". J finishes at 40 s and queues C, which starts while S is not listening.

**15. A child can run twice when a parent has an `onSuccess` hook (M)** - `run.go:558-574`, `dispatch.go`
- Expected: one run per set of parent runs (the stated purpose of `dispatches.fresh`).
- Observed: the phase becomes "succeeded" at 558, but `nextGen` happens only at 574, after the hook.
- Schedule: C depends on A and B; B's hook takes 10 s. B is "succeeded" with gen 0. A finishes and
  queues C: B does not block, so C starts and records B=0. B's hook ends, gen becomes 1 and C is
  queued; 1 > 0, so C is cancelled and run again. Without a hook the window is very small; with
  finding 5 it is 3 s.

**16. Cancelling a task that waits for a semaphore marks it "failed" (M)** - `run.go:484-486`
- Expected: "cancelled", as for a cancelled process (550-553).
- Observed: `Acquire` returns the context error and the phase becomes "failed".
- Schedule 1: two services share a one-seat semaphore; press Ctrl-C. kit returns "failed tasks" and
  runs the graph `onFailure` hook path, though nothing failed.
- Schedule 2: a waiting job (policy Never) has a watched file change. The old run sets "failed" and
  sends a poison pill; if the main loop reads it before the new run sets "waiting", kit exits.

**17. Probes start before the process does (M)** - `run.go:458-478` against 481-490 and 548
- Expected: `initialDelaySeconds` counts "after the process has started" (`types/probe.go:17`).
- Observed: probe loops start before the semaphore is acquired and before `p.Run`, which may first
  pull or build an image.
- Input: a container service with a port and a 3-minute pull. The default probe fails 20 times in
  about 100 s, cancels the pull, and finding 3 then leaves the task cancelled for good. In the
  semaphore case, a different process already on that port makes the waiting task "running" and
  starts its children.

**18. The liveness probe can cancel a pending restart (M)** - `run.go:465`, `504-512`, `562`
- Expected: a crashed service restarts after 3 s.
- Observed: the probe stays active after the process exits, because `cancel` is deferred to the
  end of the goroutine. If it reaches its threshold during the hook or the 3 s wait it calls
  `cancel()`, and `restart()` takes `<-ctx.Done()` and does nothing.
- Input: `livenessProbe: tcp://localhost:8080?period=1s&failureThreshold=2`; the service crashes.
  Two failures occur within 3 s and it is never restarted.

**19. A probe from an old run can change the new run's status (M)** - `probe.go:22-57`, `run.go:459-477`
- Expected: results of a superseded run are discarded.
- Observed: `ctx` is checked only before the request, not before `callback`, and the request does
  not use `ctx`.
- Schedule: service with `failureThreshold: 1` and policy Never; a probe request is in flight when a
  watched file changes. The old process is killed, the request fails, and the callback writes
  "failed" to the shared node. The main loop sees "failed" + Never and exits kit. In the success
  case, a late reply writes "running" and queues children for a service that is stopping.

**20. HTTP probes have no timeout (M)** - `probe.go:30`
- Input: a deadlocked service that accepts connections but never answers. `http.Get` uses
  `http.DefaultClient`, whose zero Timeout means none, so the loop blocks and the failure is never
  counted. This is the main case a liveness probe is for.

**21. TCP probe connections are not closed (L)** - `probe.go:27`
- `_, err = net.Dial(...)` drops the connection. The loop continues after readiness, so every period
  leaves one open socket on each side until a garbage collection runs net's finalizer. A service
  with a small connection limit sees these as idle clients.

**22. A probe without an action crashes kit (M)** - `probe.go:41-42`; not checked in `types/task.go:17`
- Input: `livenessProbe: {initialDelaySeconds: 5}`. After the delay the goroutine panics with
  "probe not supported". The program dies and host children, which are in their own process
  groups, are orphaned. Expected: a validation error at start.

**23. `log: /dev/null` makes tasks fail (M)** - `run.go:532-539`
- Expected: supported; the field doc says "Maybe a file, or /dev/null" (`types/task.go:41`).
- Observed: each write is followed by `file.Sync()`. fsync on a device that does not support it
  returns EINVAL (fsync(2)), and the writer returns that error. os/exec's copy goroutine stops and
  `cmd.Wait` returns the error even if the process exits 0.
- Input: `job: {command: [echo, hi], log: /dev/null}` ends "failed" with
  "sync /dev/null: invalid argument". The EINVAL is from the documented kernel behaviour, not a run.

**24. Watching a single file stops working after an atomic save (M)** - `run.go:143-181`
- Expected: each save re-runs the task.
- Observed: the file's inode is watched. Editors that write a temporary file and rename it over
  the original delete that inode: fsnotify emits Chmod/Remove and drops the watch
  (module cache `backend_inotify.go:448-451`). Only Write and Create are handled and the watch is
  not re-added.
- Input: `watch: config.yaml`; replace it with `mv new.yaml config.yaml`. No re-run now or later.

**25. `watcher.Errors` is never read (L)** - `run.go:155-180`
- `Errors` is unbuffered and `sendError` blocks until it is read (`backend_inotify.go:157`, `177-184`).
- Input: a large `git checkout` in a watched tree overflows the inotify queue. The reader blocks on
  `ErrEventOverflow` and no later change is seen.

**41. The last unterminated output line is lost (L)** - `log_writer.go:25-32`
- Input: `sh: "printf 'fatal: bad config'; exit 1"` without `log`. The text stays in `buffer` and is
  never flushed, so it is absent from the console (the log file has it).

### Configuration

**6. `Skip` ignores changes inside watched directories (H)** - `types/task.go:178-187`
- Expected: skipped only if targets are newer than all watched files. `RunSubgraph` treats a watched
  directory as recursive (`run.go:127-139`).
- Observed: only the directory's own mtime is read. Editing a file in place does not change it.
- Input: `watch: src`, `targets: bin/app`; build, then edit `src/main.go` in place. The watcher
  triggers a re-run, `Skip()` returns true and the stale binary is kept.

**12. Documented task types are not recognised (M)** - `types/task.go:37`, `204-207`, `types/task_type.go:6-7`
- The doc says `"service" or "job"`; the constants are `"Service"` and `"Job"`; there is no
  normalisation and `Validate` accepts anything.
- Input: `type: service`, no ports. `GetType()` is neither constant: `RunSubgraph` runs it as a job
  (492-502), does not queue children at start, its restart policy defaults to Never, and it is never
  complete while running. Dependents do not start until it exits.

**33. A container's `workingDir` is used as a host path (M)** - `types/task.go:153`, `run.go:122`, `types/task.go:180`, `191`
- `workingDir` is "in the container or on the host", but `envfile`, `watch` and `targets` are always
  joined with it on the host.
- Input: `image: node`, `workingDir: /app`, `watch: src`. Startup fails with `failed to stat "src"`
  because it looks for host `/app/src`. `envfile` fails likewise.

**34. The string form of `envfile` does not parse (M)** - `types/envfile.go:10`
- `type Envfile Strings` is a new defined type and does not inherit `Strings.UnmarshalJSON`.
- Input: `envfile: .env` gives "cannot unmarshal string into ... types.Envfile". Every other `Strings`
  field accepts a string, and the doc reads "Environment file (e.g. .env) to use". The list form works.

**35. Integer ports (L)** - `types/ports.go:31-34`, `types/port.go:31`
- `ports: 70000` is silently converted to 4464 by `uint16(i)`; the string form reports a range error.
- `ports: [8080]` fails, since `Port.UnmarshalJSON` accepts only an object or a string, although the
  scalar `ports: 8080` works.

**36. Wrong URL printed for defaulted host ports (L)** - `run.go:331`
- Input: `ports: 8080` leaves `HostPort` 0, and the list prints `http://localhost:0`.
  Expected `GetHostPort()`.

**37. Probe URL settings are silently changed (L)** - `types/probe.go:75`, `84-87`, `types/http_get_action.go:32`
- `?period=500ms` becomes 0 seconds, which means the 5 s default; `1500ms` becomes 1 s. Malformed
  values are ignored. The probe target's own query string (`/health?full=1`) is dropped.

### UI server

**38. A busy UI port crashes kit (M)** - `server.go:171-173`
- Input: start a second kit on the same port. `ListenAndServe` fails in a goroutine and the panic
  ends the program with no shutdown. Host processes already started have their own process groups
  and stay running. Expected: an error returned from `RunSubgraph`.

**39. `/events` hangs with more than 100 tasks (M)** - `server.go:72-77`
- The handler fills a 100-slot channel with all nodes before anything reads it. With 101 tasks the
  101st send blocks for ever, the client gets nothing, and the goroutine outlives the connection.

**40. The log tail stops after a re-run (M)** - `server.go:119-149`
- Each run truncates the file with `os.Create` (run.go:514), but the tail keeps its old offset.
- Input: open the log of a task that has written 10 KB, then trigger a re-run. The viewer shows
  nothing until the new log passes 10 KB, and then begins in the middle.
- Same loop: a line over 64 KB ends the stream with `bufio.ErrTooLong`, and a line that is partly
  written at a poll is sent as two events.

## Hypotheses (not confirmed)

- **Stale container stop.** `proc/container.go:190-195` stops by *name* in an unawaited goroutine
  when a run ends. After a natural exit and restart, that call could stop the container the new run
  has just started. The stop path makes fewer Docker calls than the start path, so the window is narrow.
- **Container left running.** If kit is cancelled during `ContainerStart`, the call returns an error
  before the stop goroutine exists (187-195). If the daemon still completes the start, the container
  remains up. This depends on daemon behaviour.
- **Graph `onFailure` hook on Ctrl-C.** `hookCtx` is cancelled by the same signals as the run
  (run.go:189). If a task has failed and the user then interrupts, `ForGraph` selects `onFailure` but
  the hook's context is already done, so it cannot start. This may be intended.
- **Process clean-up at exit.** `host.Run` does not wait for its `stop` goroutine, so kit could exit
  before SIGTERM reaches background children of a finished process.
- **Log file creation failure** (run.go:514-518): a service with policy Always goes "failed" with no
  restart, no hook and no exit, so kit idles. Intent is unclear. A task name with `/` triggers it.
- **`wg.Add` in `StartServer`** (server.go:160) runs in a goroutine and can race with `wg.Wait` on
  an immediate cancellation.
- **Zero-seat semaphore** (`semaphores: {x: 0}`): `Acquire(1)` can never succeed; not validated.
- **Unvalidated names**: a mistyped lifecycle hook is only logged when it should run; a mistyped
  `restartPolicy` (`never`) acts as a restart-on-failure policy.
- **Host tasks ignore `user`** without a warning.

## Not covered

`index.html` was only searched, not reviewed. The CLI entry point is not in the tree, so its handling
of flags, `default` tasks and exit codes was not assessed. Docker, Kubernetes and kernel behaviour
was taken from client source and documentation knowledge, not observed.

## Commands run

All were read-only except the last. The large outputs of commands 4 and 5 were saved automatically by the tool
harness outside this directory; those copies were not opened, and the files were printed again in
smaller groups. Commands 11 and 12 read only GOROOT and the module cache.

1. `cd /home/user/w-1a1e9974 && cat TASK.md; ls -laR . | head -100`
2. `cd /home/user/w-1a1e9974/internal && cat -n run.go`
3. `cd /home/user/w-1a1e9974/internal && for f in color.go dag.go dispatch.go func_writer.go log_writer.go probe.go server.go task_node.go terminal.go util/*.go verified/*/*.go proc/host.go proc/noop.go proc/proc.go; do echo "=== $f"; cat -n $f; done`
4. `cd /home/user/w-1a1e9974/internal/types && for f in *.go; do echo "=== $f"; cat -n $f; done`
5. `cd /home/user/w-1a1e9974/internal/proc && cat -n container.go kubernetes.go; cat ../../go.mod | head -40`
6. `cd /home/user/w-1a1e9974/internal/types && for f in env_vars.go envfile.go environ.go host_path.go http_get_action.go lifecycle.go metadata.go named_task.go port.go ports.go probe.go; do echo "=== $f"; cat -n $f; done`
7. `cd /home/user/w-1a1e9974/internal/types && for f in spec.go strings.go task.go task_type.go tasks.go tcp_socket_action.go volume.go volume_mount.go workflow.go workflow_v1.go; do echo "=== $f"; cat -n $f; done`
8. `cd /home/user/w-1a1e9974/internal/proc && cat -n container.go`
9. `cd /home/user/w-1a1e9974/internal/proc && cat -n kubernetes.go`
10. `cd /home/user/w-1a1e9974 && head -45 go.mod; grep -n "EventSource\|/logs\|/dag\|phase\|metrics" internal/index.html | head -60; go env GOVERSION GOMODCACHE`
11. One shell call, with `R=$(go env GOROOT); M=/root/go/pkg/mod`:
    - `grep -n "cmd.Cancel = " -A3 $R/src/os/exec/exec.go; grep -n "ctx.Done()" -B3 -A22 $R/src/os/exec/exec.go | sed -n 1,80p`
    - `grep -n "func findProcess" -A22 $R/src/os/exec_unix.go; grep -n "func (p \*Process) pidSignal" -A28 $R/src/os/exec_unix.go; grep -n "func pidfdFind" -A18 $R/src/os/pidfd_linux.go`
    - `grep -n "SetFinalizer\|AddCleanup" $R/src/net/fd_*.go`
    - `grep -n "DefaultClient = \|Timeout specifies" -A6 $R/src/net/http/client.go`
    - `ls -d $M/github.com/fsnotify/* $M/github.com/docker/docker@* $M/k8s.io/* 2>&1`
12. One shell call, with `M=/root/go/pkg/mod`, `F=$M/github.com/fsnotify/fsnotify@v1.6.1-0.20221221211819-c6f5cfa163ed/backend_inotify.go`, `D=$M/github.com/docker/docker@v27.5.1+incompatible`:
    - `grep -n "func (w \*Watcher) sendError" -A10 $F; grep -n "Errors: *make\|Errors = make\|IN_Q_OVERFLOW\|IN_DELETE_SELF\|IN_MOVE_SELF" -A4 $F`
    - `grep -n "func NestedMap(" -A10 $M/k8s.io/apimachinery@v0.27.4/pkg/apis/meta/v1/unstructured/helpers.go`
    - `grep -n "func (d \*DiscoveryClient) ServerResourcesForGroupVersion" -A8 $M/k8s.io/client-go@v0.26.2/discovery/discovery_client.go`
    - `grep -n "Unrecognized input header" -B4 $D/pkg/stdcopy/stdcopy.go; grep -n "TTY\|multiplex" $D/client/container_logs.go; sed -n '/func (cli \*Client) ImageBuild/,/^}/p' $D/client/image_build.go; grep -n "func (cli \*Client) Close" -A8 $D/client/client.go`
13. `cat > /home/user/w-1a1e9974/REPORT.md <<'EOF' ...` (wrote this report), followed by `ls -l /home/user/w-1a1e9974/REPORT.md`
