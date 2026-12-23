# Audit of the Go workflow engine (`internal/`)

Technique: manual code review only. Nothing was compiled, run or tested, and no production file was changed.
"Confirmed" means the defect follows from the code shown (plus the standard library or module source, or documented
kernel/Docker behaviour where stated). It does not mean it was reproduced. Schedules are derived by hand.
Paths are relative to `internal/`.

## Summary

| # | Severity | Location | Defect |
|---|---|---|---|
| 1 | High | `run.go:386`, `:92` | Main loop sends to its own bounded channel: permanent deadlock |
| 2 | High | `dispatch.go:16-35` | Freshness compares the max of unrelated parent counters: child re-runs are lost |
| 3 | High | `util/key_lock.go:8`, `util/key_sema.go:27` | Mutexes and semaphores share one key space |
| 4 | High | `run.go:474-492`, `:554-557` | Probe failure ends as "cancelled": never restarted, or kit exits with success |
| 5 | High | `probe.go:25-59` | Probe still runs and calls back after its run was cancelled |
| 6 | High | `probe.go:47-56`, `run.go:485-487` | One transient readiness failure restarts all dependants |
| 7 | High | `run.go:540-542` | `log: /dev/null` makes a task that writes output fail |
| 8 | High | `proc/host.go:35,56-61` | Grace period is not honoured: immediate SIGKILL |
| 9 | High | `proc/kubernetes.go:242-248` | Delete-wait loop ignores cancellation: kit cannot shut down |
| 10 | Medium | `run.go:575-578` | Children of a `restartPolicy: Always` job never start |
| 11 | Medium | `run.go:464-466` | Cancelled semaphore wait is reported as a failure |
| 12 | Medium | `run.go:299-302`, `task_node.go:56`, `verified/phase/phase.go:10` | Service that stalls while starting counts as ready |
| 13 | Medium | `run.go:497-502` | Readiness probe is not awaited when there are no ports |
| 14 | Medium | `types/task.go:178-187` | `Skip` does not look inside watched directories |
| 15 | Medium | `probe.go:32` | HTTP probe has no timeout: a hung service is never detected |
| 16 | Medium | `proc/host.go:56-62` | Process-group cleanup is not awaited |
| 17 | Medium | `proc/container.go:190-195,256-266` | Late stop of an old run can stop the new run's container |
| 18 | Medium | `proc/container.go:46-47,65-79` | Reuse hash ignores workflow env, env files, volumes and image content |
| 19 | Medium | `proc/container.go:94,141` | Build and pull errors in the response stream are ignored |
| 20 | Medium | `proc/container.go:166,206` | `tty: true` loses all container output |
| 21 | Medium | `proc/kubernetes.go:188-203` | Nil-map write panics for selectors without `matchLabels` |
| 22 | Medium | `proc/kubernetes.go:139-155` | Empty YAML document fails the task |
| 23 | Medium | `proc/kubernetes.go:131-151` | Kind ordering is only per file |
| 24 | Medium | `types/task_type.go:6`, `types/task.go:37,204` | Documented `type: service` / `job` is not recognised |
| 25 | Medium | `types/ports.go:31-35` | `ports: null` adds port 0; integers over 65535 wrap |
| 26 | Medium | `run.go:122`, `types/task.go:153,180,191` | Container `workingDir` is used as a host path |
| 27 | Medium | `run.go:143-178` | Watch is lost after an atomic save, and for nested new directories |
| 28 | Medium | `server.go:72-77` | `/events` hangs with more than 100 tasks |
| 29 | Medium | `server.go:171-173` | UI port in use crashes the whole process |
| 30 | Low | `probe.go:29` | TCP probe never closes its connection |
| 31 | Low | `run.go:327` | Prints `http://localhost:0` |
| 32 | Low | `types/strings.go:28-37` | Multi-line strings truncated, double spaces give empty arguments, null/empty rejected |
| 33 | Low | `types/envfile.go:10` | String form of `envfile` is rejected |
| 34 | Low | `types/port.go:31`, `types/ports.go:22` | `ports: [8080]` is rejected |
| 35 | Low | `types/probe.go:79-87` | Bad or sub-second probe settings silently become defaults |
| 36 | Low | `types/http_get_action.go:32,44` | Probe URL loses its query, and needs a leading `/` |
| 37 | Low | `proc/container.go:97` | `IfNotPresent` always pulls; `Always` does not pull if the container exists |
| 38 | Low | `proc/kubernetes.go:305-311,345-351` | Check-then-store race on log tails and port-forwards |
| 39 | Low | `proc/kubernetes.go:262-265` | Does not wait for resources to be ready |
| 40 | Low | `util/key_sema.go:23-27` | Zero or negative seats block tasks for ever |

## Confirmed findings

### 1. Main loop deadlocks on its own events channel
- **Where:** `run.go:92` (capacity `2*N`), `run.go:386` (`events <- poisonPill` from the main loop).
- **Expected:** the only consumer of `events` never blocks sending to it.
- **Observed:** when the channel is full, the main loop blocks at line 386 for ever. It is no longer in the `select`, so Ctrl-C is not handled either.
- **Schedule:** 3 independent no-op jobs A, B, C; capacity 6.
  1. Buffer is `[A B C]`. Main takes A, sends a pill, and starts A's goroutine: `[B C p]`.
  2. A's goroutine sends pills for "waiting", "running" and "succeeded" (buffer full, 6), then blocks on its final pill (line 399).
  3. Main takes B. The receive moves A's blocked pill into the buffer, so it is full again.
  4. Main reaches line 386 and blocks. No other receiver exists (the drain goroutine only starts in the `ctx.Done` branch).
- **Evidence:** each start is net zero for main (one receive, one send), while each task goroutine adds two or more pills. With 10 roots, 5 starts that each add 2 pills already fill the 20 slots. More tasks make it more likely.

### 2. A changed parent does not re-run its child
- **Where:** `dispatch.go:21`, `:26`, `:29-35`.
- **Expected:** a child event starts a run if any parent has a newer generation than the child's last run (the comment at lines 12-15).
- **Observed:** only the maximum over all parents is stored. Generations are independent per-parent counters, so a newer generation of one parent is hidden by a higher count of another.
- **Schedule:** C depends on A and B.
  1. Both finish: gens `{A:1, B:1}`; C runs, stored 1.
  2. A's watched file changes: `{A:2, B:1}`; C re-runs, stored 2.
  3. B's watched file changes: `{A:2, B:2}`; `newest = 2 > 2` is false, so the event is dropped (`run.go:365-367`).
- **Result:** C keeps output built from the old B. Nothing re-queues it. The stored value must be per parent.

### 3. Mutexes and semaphores share a key space
- **Where:** `util/key_lock.go:8` and `util/key_sema.go:27` both use `s.values.LoadOrStore(key, ...)` on the same map.
- **Expected:** `mutex: db` and `semaphore: db` are independent, and a mutex always has one seat.
- **Observed / inputs:**
  - A task with `mutex: db` and `semaphore: db`: `run.go:450-452` takes the only seat, then `:462-464` gets the same object and waits for itself for ever.
  - `semaphores: {db: 3}`; if a `semaphore: db` task runs first, a 3-seat object is stored. Tasks with `mutex: db` then receive it and up to 3 run together.
  - In the opposite order, the semaphore has 1 seat instead of 3.

### 4. A failed probe ends as "cancelled"
- **Where:** `run.go:474-492` sets "failed" then calls `cancel()`; `run.go:554-557` then sets "cancelled" and returns before the hook and restart code.
- **Expected:** `types/task.go:47` and `types/probe.go:11`: "it will be restarted if not" alive. With `Never`, a failure.
- **Observed:**
  - *Default service (`Always`)*, liveness fails: the process is killed, the phase becomes "cancelled", `restart()` is not reached. The service stays down and kit keeps waiting.
  - *`restartPolicy: Never`*: the pill for "failed" can make main call `cancel()` ("exiting because task failed"), but shutdown first does `wg.Wait()`, and the run overwrites the phase with "cancelled". `failures` (lines 246-257) is then empty: `RunSubgraph` returns nil and the graph `onFailure` hook does not run.
  - The task's `onFailure` hook never runs. The readiness branch has the same flaw.
- **Input:** `{sh: "sleep 1000", livenessProbe: "tcp://localhost:1?failureThreshold=1&period=1s"}`.

### 5. Probe acts after its run is cancelled
- **Where:** `probe.go:21-59`. `ctx` is checked only before `time.Sleep(delay)`; neither the sleep, the dial/GET nor the callback checks it.
- **Expected:** no status change from a cancelled run.
- **Schedule:** service with `failureThreshold=1`, period 5 s. The old probe starts sleeping at t=0. At t=1 a watched file changes; the old run is cancelled and a new one starts. At t=5 the old probe wakes:
  - port not open yet: it sets the *new* run to "failed"; with `Never`, main exits kit (`run.go:288-291`);
  - port open: it sets "running" and queues the children, then the new run's own probe does so again, bumping the generation and restarting children that just started.
- **Evidence:** the callback uses the shared `node`, not the run, and probe goroutines are not in `wg`. During shutdown a late callback can also replace "cancelled" with "running" or "failed".

### 6. A transient readiness failure restarts every dependant
- **Where:** `probe.go:47-56`, `run.go:485-487`, `run.go:431`.
- **Expected:** readiness is re-announced only after the service was considered failed (`failureThreshold`, default 20).
- **Observed:** any failure resets `successes` to 0. The next success makes `successes == 1`, so `callback(true)` fires again, `nextGen()` increments, and the child event is "fresh". Main calls `doCancel()` on the healthy child and restarts it.
- **Input:** service `db` with default thresholds, child `api`. Probe results: ok, fail, ok. `api` is killed and restarted although `db` never left "running".

### 7. `log: /dev/null` fails the task
- **Where:** `run.go:536-543`.
- **Expected:** `types/task.go:41` explicitly allows `/dev/null`.
- **Observed:** every write is followed by `file.Sync()`. On Linux `fsync` on `/dev/null` (and on ttys and pipes, e.g. `/dev/stdout`) returns `EINVAL`, so the writer returns an error. `os/exec`'s copy goroutine stops and `cmd.Wait` returns that error for a process that exited 0. A longer process loses its pipe reader and gets SIGPIPE.
- **Input:** `{sh: "echo hi", log: /dev/null}` ends as `failed: sync /dev/null: invalid argument`.
- **Evidence:** fsync(2) documents EINVAL for special files that do not support synchronisation.

### 8. Host processes are killed without a grace period
- **Where:** `proc/host.go:35` with `:56-61` and `:65-81`.
- **Expected:** SIGTERM, then SIGKILL after `terminationGracePeriodSeconds` (default 3 s).
- **Observed:** `exec.CommandContext` installs `cmd.Cancel = Process.Kill` (seen in the Go 1.27.5 source). It fires on the same `ctx.Done()` that starts `stop`. The leader therefore receives SIGKILL at the same moment as SIGTERM.
- **Input:** `terminationGracePeriodSeconds: 30`, `command: ["./server"]` that flushes data on SIGTERM. On Ctrl-C or a re-run, it is killed at once.

### 9. Kubernetes delete-wait ignores cancellation
- **Where:** `proc/kubernetes.go:242-248`.
- **Expected:** Ctrl-C stops the task.
- **Observed:** the loop exits only on NotFound. After cancellation `Get(ctx, ...)` returns a context error every time, so the loop never ends. `wg.Wait()` (`run.go:242`) then never returns. Any persistent API error has the same effect.
- **Input:** change a manifest whose live object has a finalizer; press Ctrl-C while "deleting ..." is shown.

### 10. Children of a job with `restartPolicy: Always` never start
- **Where:** `run.go:575-578`.
- **Expected:** a successful parent queues its dependants.
- **Observed:** `restart()` runs first. It waits 3 s and sends the parent's own event. Only then does `queueChildren()` run.
- **Schedule:** job P (`Always`) has child C. The channel is FIFO: main handles P and sets it to "waiting" (line 384) before it handles C's event. P is then "waiting" or "running" as a job, both of which block C (`verified/phase/phase.go`). This repeats each cycle. C can only slip through if P's next run finishes before main handles the event.

### 11. Cancelled semaphore wait becomes "failed"
- **Where:** `run.go:464-466`; compare the mutex path at `:452-454`, which sets "cancelled".
- **Expected:** cancellation is not a failure.
- **Input:** `semaphores: {s: 1}`, jobs A (long) and B, both `semaphore: s`. Press Ctrl-C while B waits. B becomes "failed: context canceled", kit returns `failed tasks: [B]`, and the graph `onFailure` hook runs.
- **Also:** if B is re-run by a file change while waiting, main can see the transient "failed" and exit kit (B defaults to `Never`).

### 12. A service that stalls while starting is treated as ready
- **Where:** `task_node.go:56-61` moves "starting" to "stalled"; `run.go:299-302` and `verified/phase/phase.go:10-11` treat "stalled" as up for a service.
- **Expected:** a starting service blocks dependants, stalled or not. `unstall` shows the code knows the difference.
- **Schedule:** C depends on job A and service B. B prints nothing for 30 s and its port is still closed, so it becomes "stalled". A then succeeds and queues C. B does not block, so C starts before B is ready. The "all requested tasks are running" logic is wrong in the same way.

### 13. Readiness probe is ignored for a service without ports
- **Where:** `run.go:497-502`.
- **Expected:** if a readiness probe exists, dependants wait for it.
- **Observed:** the test is `t.Ports != nil`, not "has a readiness probe". The task is marked running and children are queued immediately. When the probe succeeds, `queueChildren()` runs again with a new generation and restarts them.
- **Input:** `{sh: ./server, readinessProbe: "http://localhost:8080/ready"}` with one dependant (`GetType` returns Service because of the probe).

### 14. Tasks are skipped although a watched file changed
- **Where:** `types/task.go:178-187`.
- **Expected:** `:83`: skipped only if the targets are newer than the watched files. `run.go:127-139` watches directories recursively.
- **Observed:** `Skip` stats only the directory itself. Editing an existing file does not change its directory's mtime.
- **Input:** `watch: src`, `targets: bin/app`; build, then edit `src/main.go` in place. The watcher logs "re-running", then the task is "skipped" and `bin/app` stays stale. The same happens on a fresh start.

### 15. HTTP probe can hang for ever
- **Where:** `probe.go:32`. `http.Get` uses the default client: no timeout and no context.
- **Expected:** an unresponsive service counts as a probe failure.
- **Input:** a deadlocked server that accepts connections but never replies. The loop stays in one `http.Get`, `failures` stays 0, and the liveness probe never fires. Cancelling the run does not interrupt it.

### 16. Process-group cleanup is not awaited
- **Where:** `proc/host.go:56-62`. `Run` returns from `cmd.Wait()` while `stop` still sleeps for the grace period.
- **Expected:** when `Run` returns after cancellation, the group is gone.
- **Input:** `sh: "trap '' TERM; (sleep 1000) >/dev/null 2>&1 & wait"`. The ignored SIGTERM is inherited. On Ctrl-C the leader is SIGKILLed (finding 8), `Wait` returns as the child holds no pipe, and kit can exit before the later SIGKILL is sent. The child is orphaned. On a re-run, the new instance overlaps the old child for the grace period (for example, port in use).

### 17. An old run can stop the new run's container
- **Where:** `proc/container.go:190-195`, `:256-266`.
- **Expected:** a run stops only its own container instance.
- **Observed:** `stop` runs in a goroutine that `Run` does not await, and finds the container by name.
- **Schedule:** the container exits; `restart()` calls `cancel()`, waking the old stop goroutine, and queues the task. The new run reuses the same container and calls `ContainerStart`. If the old goroutine is delayed (new client, version negotiation, list), its `ContainerStop` arrives after that start and stops the new run.

### 18. A stale container is reused after a configuration change
- **Where:** `proc/container.go:46-47`, `:65-79`.
- **Expected:** changed configuration recreates the container.
- **Observed:** the hash covers only `c.Task`. It omits workflow `env`, the *contents* of env files, `volumes` host paths, and the Dockerfile and build context. On a match, build/pull is skipped, creation returns a conflict that is ignored, and the old container is started.
- **Inputs:** change workflow `env: {LEVEL: debug}` and re-run: the old value is used. Or `image: ./app`, `watch: app`: edit the source; the task re-runs and logs "container already exists, skipping build/pull", so the old code runs.

### 19. Image build and pull errors are ignored
- **Where:** `proc/container.go:94-96`, `:141-143`.
- **Expected:** a failed build fails the task with that error.
- **Observed:** the Docker API reports errors after the headers as `{"errorDetail":...}` in a 200 response. The code only copies the stream.
- **Input:** a Dockerfile with `RUN false`, where an earlier build tagged `c.name` and the container was removed. The build fails, and the task silently runs the *old* image. Without an old image the user sees a misleading "No such image".

### 20. TTY containers lose their output
- **Where:** `proc/container.go:166` (`Tty: c.TTY`) and `:206` (always `stdcopy.StdCopy`).
- **Expected:** output of a `tty: true` task is logged.
- **Observed:** Docker does not multiplex TTY logs. `StdCopy` returns "Unrecognized input header" on raw text (seen in the module source), the code logs it, and copying ends. No output is shown, so the task is also marked stalled.

### 21. Panic for a selector without `matchLabels`
- **Where:** `proc/kubernetes.go:188-192`; also `:199-203`.
- **Expected:** a valid manifest is applied, or an error is returned.
- **Observed:** `NestedMap` returns a nil map and no error if the field is absent (seen in apimachinery v0.27.4). `labels[nameLabel] = ...` panics with "assignment to entry in nil map". Nothing recovers, so kit crashes.
- **Input:** a Deployment whose selector uses only `matchExpressions`, which is valid Kubernetes.

### 22. An empty YAML document fails the task
- **Where:** `proc/kubernetes.go:139-155`.
- **Expected:** empty or comment-only documents are ignored, as `kubectl` does.
- **Observed:** the nil object is kept. `ServerResourcesForGroupVersion("")` returns "groupVersion shouldn't be empty" (seen in client-go v0.26.2).
- **Input:** a file ending in `\n---\n`, or typical Helm output with a comment-only document.
- **Related:** the split needs exactly `\n---\n`, so CRLF files and `--- # comment` separators are not split.

### 23. Resources are not ordered across files
- **Where:** `proc/kubernetes.go:131-151`; `uns` is created and sorted inside the per-file loop.
- **Expected:** comment at `:408`: "namespaces get applied before deployments".
- **Input:** directory with `app.yaml` (Deployment in namespace `foo`) and `namespace.yaml` (Namespace `foo`). `WalkDir` is lexical, so the Deployment is created first and fails with "namespaces foo not found". The task is a job by default and is not retried.

### 24. The documented task type values do not work
- **Where:** `types/task.go:37` documents `"service"` or `"job"`; `types/task_type.go:6-7` defines `"Job"` and `"Service"`. `GetType` returns the raw string and `Validate` does not check it.
- **Expected:** `type: service` is a service, or is rejected.
- **Observed:** it equals neither constant. `run.go:496` takes the job branch, so children are not queued at start; `GetRestartPolicy` returns "Never"; `run.go:302` never sees it as complete.
- **Input:** `{type: service, sh: ./worker}` with a dependant: the dependant never starts and kit waits for ever. `restartPolicy` has the same lack of validation: `never` behaves as "restart on failure".

### 25. Port parsing accepts null and out-of-range values
- **Where:** `types/ports.go:31-35`.
- **Observed / inputs:**
  - `ports: null` (an empty YAML key): `encoding/json` calls `UnmarshalJSON` with `null`; unmarshalling null into an int succeeds with 0, so `Port{0}` is added. The job becomes a *service* with a readiness probe on port 0 that always fails.
  - `ports: 70000` is stored as `uint16(70000)` = 4464 without an error.
- **Expected:** no ports, and a range error (which the string form does give).

### 26. The container working directory is used on the host
- **Where:** `run.go:122`; `types/task.go:153`, `:180`, `:191`.
- **Expected:** `types/task.go:61`: the working directory "in the container or on the host". For an image task it is a container path.
- **Input:** `{image: node, workingDir: /app, watch: src}`. Kit stats `/app/src` on the host and exits with `failed to stat "src"`. `envfile` fails the same way, and `targets` are never found.
- **Related:** `filepath.Join(workingDir, "/abs/x")` gives `workingDir/abs/x`, so absolute `watch`, `envfile`, `targets` and `manifests` paths break when `workingDir` is set.

### 27. File watching stops working
- **Where:** `run.go:143-147`, `:159-178`.
- **Observed / inputs:**
  - `watch: config.yaml`, saved by an editor that writes a temporary file and renames it over the original. The inotify watch is on the replaced inode. Kit gets Chmod/Remove, not Write or Create, so there is no re-run, and the watch is never added again. Later saves are missed too.
  - `mkdir -p src/a/b` in a watched `src`: only `src/a` is added (line 171). If `b` exists by then, no event for it arrives and files under `b` are never watched.
  - Deleting or renaming a file away in a watched directory does not trigger a re-run.

### 28. `/events` hangs for large workflows
- **Where:** `server.go:72-77`.
- **Observed:** the handler puts every node into a channel of capacity 100 before it starts reading. The 101st send blocks for ever, and does not notice a client disconnect.
- **Input:** a subgraph of 101 tasks; open the UI. It gets no live updates, and each reconnect leaks a goroutine.

### 29. UI port conflict crashes kit
- **Where:** `server.go:171-173`.
- **Expected:** an error and an orderly shutdown.
- **Observed:** `panic(err)` in a goroutine ends the process. Tasks have already been started, each in its own process group (`Setpgid`), so running host processes can be orphaned.
- **Input:** start two workflows with the same UI port.

### 30. TCP probe leaks connections
- **Where:** `probe.go:29` discards the `net.Conn` without closing it.
- **Observed:** one open connection per success and period, until the garbage collector happens to finalise it. A server that handles one connection at a time, or has a small connection limit, is blocked by its own probe.

### 31. Wrong URL in the "running" message
- **Where:** `run.go:327` prints `port.HostPort` instead of `port.GetHostPort()`.
- **Input:** `ports: 8080` (`types/ports.go:33` leaves `HostPort` 0) or `{containerPort: 8080}`. Prints `http://localhost:0`.

### 32. String-form lists are parsed wrongly
- **Where:** `types/strings.go:24-37`.
- **Observed / inputs:**
  - `"echo one\necho two"` (a YAML block scalar): only the first CSV record is read; the second line is dropped without an error.
  - `"echo  hi"` (two spaces) gives `["echo", "", "hi"]`, with an extra empty argument.
  - `null` or `""` (for example, an empty `dependencies:` key) fails with "failed to read string ...: EOF".

### 33. `envfile: .env` is rejected
- **Where:** `types/envfile.go:10`. `type Envfile Strings` is a new defined type and does not inherit `Strings.UnmarshalJSON`.
- **Expected:** the string form works, as for every other `Strings` field (doc: "Environment file (e.g. .env) to use").
- **Observed:** `{"envfile": ".env"}` gives "cannot unmarshal string into Go value of type types.Envfile"; only the list form works.

### 34. `ports: [8080]` is rejected
- **Where:** `types/ports.go:22` with `types/port.go:31-34`.
- **Observed:** `Port.UnmarshalJSON` accepts an object or a string, not a number, so the array form fails although the scalar `ports: 8080` works.

### 35. Invalid probe settings are silently replaced
- **Where:** `types/probe.go:79-87`, `:91-94`; parse errors are discarded.
- **Inputs:** `?period=500ms` is truncated to 0 and becomes the default 5 s. `?failureThreshold=abc` becomes 20. `?period=10` (no unit) becomes 5 s.

### 36. Probe URLs are changed
- **Where:** `types/http_get_action.go:32`, `:44`, `types/probe.go:72-76`.
- **Inputs:** `http://localhost:8080/health?full=1` is requested without its query. `httpGet: {port: 8080, path: healthz}` becomes `http://localhost:8080healthz`, an invalid port, so the probe always fails.

### 37. `imagePullPolicy` is not implemented as documented
- **Where:** `proc/container.go:78-79`, `:97`; the documented values are at `types/task.go:45`.
- **Observed:** `IfNotPresent` pulls even if the image is present, so it fails offline. `Always` does not pull if the named container already exists.

### 38. Duplicate log tails and port-forwards
- **Where:** `proc/kubernetes.go:305-311`, `:345-351`: `Load` then `Store` instead of `LoadOrStore`.
- **Schedule:** two pod updates close together start two goroutines; both `Load` before either stores. Logs are then printed twice. For port-forwards, the second fails to bind, and its deferred `Delete` removes the first one's key. Each later pod event tries again and logs an error.

### 39. Manifests tasks do not wait for readiness
- **Where:** `proc/kubernetes.go:262-265`.
- **Expected:** `types/task.go:57`: "Once running the task will wait for the resources to be ready."
- **Observed:** without ports, it returns success directly after the create calls, and dependants start against resources that are not ready.

### 40. Zero or negative semaphore seats are accepted
- **Where:** `util/key_sema.go:23-27`; no validation in `run.go`.
- **Input:** `semaphores: {s: 0}` and a task with `semaphore: s`. `Weighted.Acquire(1)` with size 0 waits until the context ends (seen in x/sync v0.22.0). The task hangs instead of giving a configuration error.

## Hypotheses (not confirmed)

- **H1. Service with `restartPolicy: Never` or `OnFailure` is stopped as soon as it is ready** (`run.go:305-318`). The code removes a *running* service from `pendingTasks`, then cancels everything. This follows from the code, but the comment "Services are complete when running" suggests it may be intended.
- **H2. Unrelated containers are force-removed** (`proc/container.go:65-67`). Any container with the task's name and no kit label (for example, the user's own `postgres`) has a different hash and is removed. This may be a design choice.
- **H3. A watcher can wedge.** `watcher.Errors` is never read (`run.go:155-180`). If `sendError` blocks until it is read, one inotify queue overflow stops all later events. I saw the calls in fsnotify but did not read the body of `sendError`.
- **H4. Stale status overwrite.** `setNodeStatus` is not tied to a run. If a run ends successfully just as a file event arrives, "succeeded" could overwrite the new run's "waiting" and make kit exit early. The window is small.
- **H5. Container left running.** If the context is cancelled during `ContainerStart`, after the daemon has accepted it, `Run` returns before the stop goroutine exists (`proc/container.go:187-195`).
- **H6. First container output lost.** `Since` is taken after the start and truncated to seconds (`proc/container.go:200`). Output printed just before a second boundary may be omitted.
- **H7. Late SIGKILL to a reused process group.** `proc/host.go:75-76` signals `-pid` after the grace period even if the group has gone.
- **H8. Missing hook tasks are not validated.** `lifecycle.onFailure: typo` is only logged when the hook should run (`run.go:600-604`), unlike unknown dependencies, which are rejected at the start.

## Limits

- Not run: `go build`, `go vet`, `go test`, the race detector. No tests or models were added.
- `index.html` was only searched for its server endpoints, not reviewed.
- Docker, Kubernetes, kernel and inotify behaviour not marked "seen in source" is from documentation knowledge, not observation.
- The callers of `RunSubgraph` are not in this directory, so exit-code statements are about its return value.

## Commands run

Shell commands (source reading only; the last two groups read the Go installation and module cache):

1. `cd /home/user/w-a7784222; cat TASK.md; ls -laR . | head -60`
2. `cd internal; cat -n run.go; for f in dag.go dispatch.go func_writer.go log_writer.go probe.go task_node.go; do echo; cat -n $f; done; find util verified -type f | xargs wc`
3. `cd internal; for f in proc/*.go; do echo; cat -n $f; done`
4. `cd internal; for f in types/*.go server.go color.go terminal.go; do echo; cat -n $f; done`
   (the output of 2-4 was too long, and the tool harness itself saved copies outside this directory; I did not open them and re-read the sources with 5-8)
5. `cd internal; for f in dag.go dispatch.go func_writer.go log_writer.go probe.go task_node.go color.go terminal.go server.go; do echo; cat -n $f; done`
6. `cd internal; for f in proc/host.go proc/noop.go proc/proc.go types/e*.go types/h*.go types/l*.go types/m*.go types/n*.go; do echo; cat -n $f; done`
7. `cd internal; for f in types/p*.go types/s*.go; do echo; cat -n $f; done`
8. `cd internal; for f in types/task*.go util/*; do echo; cat -n $f; done; find verified -type f | xargs wc`
9. `cd internal; for f in verified/*/*.go types/v*.go types/tcp*.go types/w*.go; do echo; cat -n $f; done; ls types; cat ../go.mod | head -50; grep -n "phase\|EventSource\|/logs\|/dag" index.html | head -60`
10. `go env GOROOT; go env GOMODCACHE; go version`; `sed -n` on `$GOROOT/src/os/exec_unix.go` and `exec_linux.go` (`signal`, `findProcess`, `pidSignal`); `grep -n` in the fsnotify module; `ls -d` of the docker, client-go and x/sync modules
11. `ls -d` of the fsnotify and apimachinery modules; `grep -n` in fsnotify `backend_inotify.go`, client-go `discovery_client.go` and docker `stdcopy.go`; `sed -n` on `os/exec/exec.go` (`CommandContext`), x/sync `semaphore.go` (`Acquire`) and apimachinery `unstructured/helpers.go` (`NestedMap`)
12. `cd $GOROOT/src; grep -n "literalStore" -A22 encoding/json/decode.go; sed -n` on `os/exec_unix.go` (`convertESRCH`); `grep -n "ErrProcessDone = " os/*.go`

File-tool reads: `internal/run.go`, `internal/proc/container.go`, `internal/proc/kubernetes.go`. File-tool write: `REPORT.md`.
