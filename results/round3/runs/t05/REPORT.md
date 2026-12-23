# Audit of the workflow engine under `internal/`

Method: manual code review only. Nothing was compiled, run or tested. No production file was changed.

"Confirmed" means that the behaviour follows directly from the code in this directory, plus the
dependency or standard library source where cited. It does not mean that it was reproduced.
Findings that need a particular interleaving say "race". Anything that rests on a fact I could not
read in source is in "Hypotheses", or has the dependency stated in the finding.

Line numbers refer to files under `internal/`. Severity is my own judgement.

## Summary

| # | Sev. | Location | Defect |
|---|---|---|---|
| 1 | High | run.go:464-472, 546-551 | A failed liveness or readiness probe stops the task for good; it is not restarted |
| 2 | High | probe.go:45-57, run.go:474-477 | One transient probe failure restarts all dependents |
| 3 | High | run.go:386-574 | Probes outlive a finished task and can later mark it failed |
| 4 | High | run.go:454-456 | Cancelling a wait for a semaphore is reported as a task failure |
| 5 | High | run.go:553-572 | Dependents run twice when a parent has an `onSuccess` hook |
| 6 | High | proc/host.go:35 | Processes get SIGKILL immediately; the grace period is not honoured |
| 7 | High | server.go:72-77 | `/events` hangs with more than 100 tasks, and then blocks shutdown |
| 8 | High | types/task.go:179-187 | `Skip` ignores changes to files inside a watched directory |
| 9 | High | proc/container.go:61-80 | Changed Dockerfile or build context is not rebuilt |
| 10 | High | run.go:109-137, 510-512 | Watching a tree that contains `logs/` gives an endless re-run loop |
| 11 | High | run.go:530-536 | `log: /dev/null`, a documented value, makes the task fail |
| 12 | High | proc/kubernetes.go:242-248 | Wait for deletion ignores cancellation, so shutdown hangs |
| 13 | Med | run.go:546-572, proc/kubernetes.go:401-403 | A cancelled run that returns nil counts as success |
| 14 | Med | run.go:569-572 | `restartPolicy: Always` job delays, and can lose, the start of its dependents |
| 15 | Med | run.go:486-492 | Readiness probe ignored when a service has no ports |
| 16 | Med | task_node.go:56-61, verified/phase/phase.go:10 | A stalled service that is still starting counts as ready |
| 17 | Med | run.go:349-374, 421 | A dependent can start against a parent that is about to re-run (race) |
| 18 | Med | proc/container.go:88-96, 135-143 | Image build and pull errors in the response stream are ignored |
| 19 | Med | proc/container.go:46-47 | Changes to workflow env, env files or volumes do not recreate the container |
| 20 | Med | proc/container.go:206 | All output is lost when `tty: true` |
| 21 | Med | proc/container.go:190-195 | Late stop of the old run can stop the new container (race) |
| 22 | Med | proc/kubernetes.go:188-203 | Nil map write panics on valid or malformed workloads |
| 23 | Med | proc/kubernetes.go:139-155 | A trailing `---` or a comment-only document fails the task |
| 24 | Med | types/ports.go:29-32 | Integer port is truncated to 16 bits |
| 25 | Low | types/ports.go:31, run.go:327 | Ready message prints `http://localhost:0` |
| 26 | Med | types/port.go:31-35 | `ports: [8080]` is rejected |
| 27 | Med | types/envfile.go:10 | `envfile: .env` is rejected |
| 28 | Med | types/task.go:153 | Env file is looked up in the container's working directory |
| 29 | Med | types/task.go:17-33, 204-213 | Documented `type: service` is accepted but treated as neither type |
| 30 | Med | probe.go:41-42 | A probe without an action panics the whole program |
| 31 | Med | probe.go:27, 30 | Probes leak TCP connections and have no timeout or cancellation |
| 32 | Low | types/probe.go:80-94 | Probe URL values are silently rounded or dropped |
| 33 | Med | run.go:143-148, 161-178 | Watching a single file stops after an atomic save |
| 34 | Med | run.go:155-179 | `watcher.Errors` is never read, so one error stops the watcher |
| 35 | Low | run.go:169-172 | Nested new directories are not watched |
| 36 | Med | server.go:171-173 | UI port in use panics and orphans running processes |
| 37 | Med | server.go:110-149, run.go:509-512 | UI log view goes stale after a re-run |
| 38 | Low | server.go:120-134 | UI log view splits partial lines and stops at lines over 64 KiB |
| 39 | Med | log_writer.go:19-35 | Last line without a newline is lost; stdout and stderr lines can merge |
| 40 | Low | proc/container.go:97 | `IfNotPresent` always pulls |
| 41 | Low | types/strings.go:28-36 | Command strings: later lines dropped, repeated spaces add empty arguments |
| 42 | Low | proc/kubernetes.go:131-148 | Kind ordering applies only within one file |

## Confirmed findings: scheduling and task lifecycle

### 1. A failed probe stops the task for good
- **Where:** `run.go:464-472` and `473-484` (callbacks), `546-551` (result), `553-566` (skipped restart).
- **Expected:** `types/task.go:47` and `types/probe.go:11` say the task "will be restarted if not" alive.
- **Observed:** the callback sets "failed" and calls `cancel()`. `p.Run` then returns an error with
  `ctx.Err() == context.Canceled`, so line 548 sets "cancelled" and returns. That skips `restart()`
  and the `onFailure` hook. "cancelled" also overwrites "failed", so shutdown (line 253) does not count
  the task as failed and kit can return nil.
- **Input:** a service `sh: ./server` with a `livenessProbe` and the default policy `Always`. The server
  deadlocks and the probe fails 20 times. The service is killed and stays "cancelled".
- **Evidence:** the only restart paths are lines 562-571, after the early return at 550.

### 2. One transient probe failure restarts all dependents
- **Where:** `probe.go:45-57`, with `run.go:474-477` and `423-432`.
- **Expected:** a failure below `failureThreshold` changes nothing for a task that is already ready.
- **Observed:** any single failure sets `successes = 0`. The next success brings `successes` back to the
  threshold (default 1), so `callback(true)` fires again. It calls `queueChildren`, which increments `gen`.
  `dispatches.fresh` then returns true, and the main loop cancels and restarts every direct dependent.
- **Schedule:** service `db`, dependent service `api`. Probes of `db`: ok, fail, ok. `api` is
  started after the first ok and killed and restarted after the third probe, although `db` never went down.
- **Evidence:** `probeLoop` keeps no "already ready" state; `dispatch.go:21-24` accepts any higher gen.

### 3. Probes outlive a finished task
- **Where:** `run.go:386-574`; probes are started at 471 and 483.
- **Expected:** probing ends when the run ends.
- **Observed:** the run's `cancel` is called only by a probe failure, by `restart`, or by a later event. A
  run that ends normally, with no restart, never cancels its context. Its probe loops continue, and
  after `failureThreshold` failures they overwrite "succeeded" with "failed".
- **Input:** `seed: {type: Job, sh: ./seed, ports: "9000"}` beside a long-running requested service.
  `seed` exits 0. Its implicit TCP probe (`types/task.go:112`, which does not check the type) then fails
  20 times at 5 s intervals. After about 100 s `seed` becomes "failed". A job's policy is "Never",
  so line 288 stops the whole workflow with an error.
- **Evidence:** there is no `defer cancel()` in the goroutine.

### 4. Cancelled semaphore wait is reported as a failure
- **Where:** `run.go:454-456`.
- **Expected:** "cancelled", as at line 549.
- **Observed:** `Acquire` returns `ctx.Err()` on cancellation, and the code always sets "failed".
- **Schedule A:** semaphore `s` has 1 seat; task A holds it and B waits. Press Ctrl-C. B becomes "failed",
  so kit returns `failed tasks: [B]` and runs the graph `onFailure` hook.
- **Schedule B (race):** same state, and a file watched by job B changes. The main loop cancels the old
  run of B, which sets "failed". If the main loop handles the resulting poison pill before the new run
  sets "waiting", line 288 stops the whole workflow.
- **Evidence:** `golang.org/x/sync/semaphore` `Acquire` returns `ctx.Err()`; line 253 collects "failed".

### 5. Dependents run twice when a parent has an `onSuccess` hook
- **Where:** `run.go:556`, `560`, `572`, with `361-369` and `423-424`.
- **Expected:** one run of the child after all parents finish. This is the purpose of `dispatch.go`.
- **Observed:** the parent becomes "succeeded" at 556, but its `gen` is incremented only at 572, after the
  hook has run. In between, the parent does not block the child but still has its old gen.
- **Schedule:** C depends on P1 and P2. P1 has an `onSuccess` hook that takes 5 s.
  1. P1 succeeds; its hook starts; P1 gen is 0.
  2. P2 succeeds, gen 1, and queues C. No parent blocks, so C starts with gens `{P1:0, P2:1}`.
  3. The hook ends; P1 gen becomes 1 and C is queued. `1 > 0` is fresh, so C is cancelled and run again.
- **Impact:** a non-idempotent C, such as a migration, is killed midway and repeated. Without a hook the
  same window exists but is very short. With `Always` it lasts at least 3 s (see 14).

### 13. A cancelled run that returns nil counts as success
- **Where:** `run.go:546-572`; `proc/kubernetes.go:401-403`; `proc/container.go:211-217`.
- **Expected:** a run stopped by cancellation ends as "cancelled".
- **Observed:** line 548 checks for cancellation only if `err != nil`. The Kubernetes runner returns nil
  whenever its context is cancelled. The container runner waits with a background context and returns nil
  when the container exits 0 after being stopped. Both then become "succeeded", run `onSuccess` and
  queue dependents.
- **Input:** a manifests task with `ports` and `lifecycle.onSuccess: notify`. Press Ctrl-C: `notify` runs.
  A failed probe on that task also ends as "succeeded".
- **Note:** host processes are not affected; `exec.Cmd.Wait` reports `ctx.Err()` after its own cancel.

### 14. `Always` job delays, and can lose, the start of its dependents
- **Where:** `run.go:569-572`.
- **Expected:** dependents are queued when the job succeeds.
- **Observed:** `restart()` blocks for 3 s and sends the job's own restart event before `queueChildren()`
  runs. The new run then waits only for the node lock. If it sets "waiting" (line 421) before the main
  loop handles the child event, the child is blocked and the event is dropped.
- **Input:** `poll: {sh: ./poll, restartPolicy: Always}` with dependent `report`. `report` starts at least
  3 s late on every cycle, and is not started in cycles where it loses the race.
- **Evidence:** the order of lines 570 and 572; the `continue` at line 358. The delay is certain; the loss
  is a race.

### 15. Readiness probe ignored when a service has no ports
- **Where:** `run.go:486-492`.
- **Expected:** dependents wait for the configured `readinessProbe`.
- **Observed:** the branch tests only `t.Ports != nil`. Without ports the service is "running" at once and
  queues its children, before the process has even started. When the probe later succeeds, the children are
  queued again with a new gen, so they are cancelled and restarted.
- **Input:** `db: {sh: ./db, readinessProbe: "tcp://localhost:5432"}` and `api` depending on `db`.

### 16. A stalled service that is still starting counts as ready
- **Where:** `task_node.go:56-61`; `verified/phase/phase.go:10-11`; `run.go:299-302`.
- **Expected:** a "starting" service blocks dependents and is not reported as running.
- **Observed:** `markStalled` turns "starting" into "stalled". `Blocked` treats every stalled service as up,
  and the main loop counts it as complete.
- **Schedule:** a service with ports is silent for 30 s while it loads. It becomes "stalled", and
  the stalled timer itself sends no poison pill, but the next poison pill from any task prints
  "all requested tasks are running". If a file watched by a dependent changes, the dependent starts now.
- **Evidence:** the old phase is kept only in the message text, which neither consumer reads.

### 17. A dependent can start against a parent that is about to re-run (race)
- **Where:** `run.go:349-374`, `421`.
- **Expected:** once a parent is dispatched again, it blocks its dependents.
- **Observed:** the main loop dispatches the parent but does not change its phase. The parent's goroutine
  sets "waiting" later. Until then the parent still reads "succeeded".
- **Schedule:** jobs `build` and `test` (depends on `build`) watch the same file. One save queues `build`, then
  `test`. The main loop starts `build`'s goroutine and handles `test` before that goroutine reaches line
  421. `test` runs against the old build. If `test` is the only requested task and finishes first, kit
  exits successfully and cancels the new build.

## Confirmed findings: file watching

### 8. `Skip` ignores changes inside a watched directory
- **Where:** `types/task.go:179-187`.
- **Expected:** the task runs if any watched file is newer than the targets. `run.go:127-139` watches
  directories recursively.
- **Observed:** `Skip` uses only the modification time of the watched path itself. Editing an existing file
  does not change its directory's modification time.
- **Input:** `build: {sh: go build -o app ./src, watch: src, targets: app}`. Build, then edit
  `src/main.go` in place. The watcher re-runs `build`, which becomes "skipped" with a stale `app`.

### 10. Watching a tree that contains `logs/` gives an endless re-run loop
- **Where:** `run.go:109` (creates `logs`), `127-137` (watches all subdirectories), `510-512`, `161-178`.
- **Expected:** kit's own log files do not trigger re-runs.
- **Observed:** each run renames and creates `logs/<task>.log`. These are create events in a watched
  directory, so the task is cancelled and re-run after 100 ms, which creates the log file again.
- **Input:** `app: {sh: ./app, watch: "."}` with no `workingDir`. The service restarts for ever, and a job
  that needs longer than the debounce period may never finish. Log writes also count as changes.

### 33. Watching a single file stops after an atomic save
- **Where:** `run.go:143-148`, `161-178`.
- **Observed:** many editors save by renaming a temporary file over the original. The inotify watch
  belongs to the old file and is lost, and remove and rename events are not handled or re-added.
- **Input:** `watch: config.yaml`, saved by such an editor. There is no re-run for that or any later save.
- **Evidence:** the fsnotify source, `backend_inotify.go:246-254`, warns about exactly this and advises
  watching the parent directory.

### 34. `watcher.Errors` is never read
- **Where:** `run.go:155-179`.
- **Observed:** fsnotify's `sendError` (`backend_inotify.go:177-184`) blocks until the error is received or
  the watcher closes. After one error, such as a queue overflow, its reader goroutine blocks.
- **Input:** a branch switch overflows the inotify queue. File watching for that task stops silently.

### 35. Nested new directories are not watched
- **Where:** `run.go:169-172`.
- **Observed:** only the created directory is added, not directories already inside it.
- **Input:** `mkdir -p src/a/b` in a watched `src`. If `b` exists before `src/a` is added, there is no
  event for `b`, and changes to `src/a/b/x.go` are missed.

## Confirmed findings: process handling

### 6. Host processes get SIGKILL immediately
- **Where:** `proc/host.go:35`, against `65-81`.
- **Expected:** SIGTERM, then SIGKILL after `terminationGracePeriodSeconds`.
- **Observed:** the command is made with `exec.CommandContext`, and `cmd.Cancel` is not replaced. Its default
  is `cmd.Process.Kill()` (Go `os/exec/exec.go:501-503`), called as soon as the context ends. This
  races with the SIGTERM sent by `stop`, so the main process has no usable grace period.
- **Input:** `terminationGracePeriodSeconds: 30` and a server that drains requests on SIGTERM. Press
  Ctrl-C: the server is killed at once.
- **Related:** `Run` does not wait for the `stop` goroutine. A child that ignores SIGTERM and has redirected
  its output does not delay `Wait`. If kit exits within the grace period, that child is never killed.

### 11. `log: /dev/null` makes the task fail
- **Where:** `run.go:530-536`.
- **Expected:** it works; `types/task.go:41` documents "Maybe a file, or /dev/null".
- **Observed:** each write is followed by `file.Sync()`, and its error is returned from the writer. That
  ends the `os/exec` copy goroutine, and `Wait` returns the error even if the process exits 0. The process
  may also get SIGPIPE on later writes.
- **Input:** `t: {sh: "echo hi", log: /dev/null}` ends as "failed".
- **Depends on:** Linux `fsync` returning `EINVAL` for `/dev/null`. This is documented for special files that
  do not support synchronisation, but I did not run it here. The same applies to pipes and terminals.

### 9. Changed Dockerfile or build context is not rebuilt
- **Where:** `proc/container.go:61-80`.
- **Expected:** a changed image directory is rebuilt, particularly after a `watch` event.
- **Observed:** the hash covers only the task definition. If a container with that name and hash exists, the
  build is skipped and the old container is started again. Containers are stopped but not removed.
- **Input:** `api: {image: ./api, watch: ./api, ports: "8080"}`. Edit `api/main.go`: kit logs "container
  already exists, skipping build/pull" and runs the old code.

### 18. Image build and pull errors are ignored
- **Where:** `proc/container.go:88-96`, `135-143`.
- **Observed:** Docker reports failures after the start of a build or pull as JSON messages inside a
  successful response. The code copies that stream to stdout and never looks for an error.
- **Input:** a Dockerfile with `RUN false`, when an image tagged with the task name exists from an earlier
  build. The build fails, and kit creates a container from the old image. With no old image, the user gets
  a misleading "no such image" error.
- **Depends on:** the Docker API's stream error convention, which I know but did not look up here.

### 19. Container hash misses part of the configuration
- **Where:** `proc/container.go:46-47`, `73`, `163-177`.
- **Observed:** the container is created with workflow env, env file contents and volume host paths. None
  of these is in the hash, which covers `c.Task` only.
- **Input:** run once with workflow `env: {MODE: a}`, change it to `b`, run again. The existing container
  is reused with `MODE=a`.

### 20. All output is lost with `tty: true`
- **Where:** `proc/container.go:166`, `206`.
- **Observed:** a container with a TTY sends a raw stream, but the code always calls `stdcopy.StdCopy`, which
  expects framed data. It fails with "Unrecognized input header" (`stdcopy.go:138`). The code logs
  that and goes on, so no output is shown or stored.
- **Input:** `{image: alpine, tty: true, command: "echo hello"}`.

### 21. Late stop of the old run can stop the new container (race)
- **Where:** `proc/container.go:190-195`, `256-283`; `run.go:374`, `503-504`.
- **Observed:** each run leaves a goroutine that waits for its context and then stops the container *by
  name*. After a normal exit the context is still open. It is cancelled only when the next run is
  dispatched, so the old stop and the new start run at the same time on the same container.
- **Schedule:** the container exits 1 and `restart` cancels. The old goroutine connects and lists containers.
  The new run starts the container. The old goroutine then calls `ContainerStop` and stops the new run.

### 12. Wait for deletion ignores cancellation
- **Where:** `proc/kubernetes.go:242-248`.
- **Observed:** the loop ends only on NotFound. After cancellation `Get` returns a context error, so the
  loop continues for ever. `Run` never returns and `wg.Wait()` (`run.go:242`) blocks shutdown.
- **Input:** change the manifest of a resource whose deletion waits on a finalizer, then press Ctrl-C while
  it is being deleted. Kit hangs. A permanent API error, such as Forbidden, also loops without a message.

### 22. Nil map write panics
- **Where:** `proc/kubernetes.go:188-192`, `199-203`.
- **Observed:** `NestedMap` returns a nil map, false and no error if the field is missing
  (`unstructured/helpers.go:184-188`). The code ignores "found" and writes to the map.
- **Input:** a Deployment whose selector uses only `matchExpressions`, which is valid. The panic is in a task
  goroutine with no recover, so kit crashes and leaves other tasks' processes running.

### 23. A trailing separator or comment-only document fails the task
- **Where:** `proc/kubernetes.go:139-155`.
- **Observed:** empty documents are not skipped. Their API version is "", and
  `ServerResourcesForGroupVersion("")` returns "groupVersion shouldn't be empty"
  (`discovery_client.go:331-333`).
- **Input:** a file that ends with `\n---\n`, or a Helm output document that holds only a comment.

### 42. Kind ordering applies only within one file
- **Where:** `proc/kubernetes.go:131-148`.
- **Expected:** the comment at 408 says namespaces are applied before deployments.
- **Observed:** sorting happens per file, and files are applied in path order.
- **Input:** `app.yaml` has a Deployment in namespace `demo`; `namespace.yaml` creates `demo`. On a clean
  cluster the Deployment is created first and is rejected.

### 40. `IfNotPresent` always pulls
- **Where:** `proc/container.go:97`.
- **Observed:** every value other than "Never" pulls when there is no container, even if the image is local.
- **Input:** `imagePullPolicy: IfNotPresent` with a local-only image. The pull fails and so does the task.

### 39. Terminal output can be lost or merged
- **Where:** `log_writer.go:19-35`.
- **Observed:** text is printed only at a newline and nothing flushes the rest at exit. Stdout and stderr
  also share one line buffer.
- **Input:** `sh: "printf 'fatal: no config'; exit 1"` shows no message on the terminal, although the log file
  has it. If stdout writes `abc` and stderr then writes `err\n`, the terminal shows `abcerr`.

## Confirmed findings: probes

### 30. A probe without an action panics the program
- **Where:** `probe.go:41-42`; not rejected by `types/task.go:17-33`.
- **Input:** `readinessProbe: {periodSeconds: 1}`. After the initial delay the goroutine panics. Kit crashes
  and leaves the task processes, which have their own process groups, running.

### 31. Probes leak connections and have no timeout
- **Where:** `probe.go:27`, `30`, `18`, `58`.
- **Observed:** the TCP connection is discarded without `Close`, so it stays open until garbage collection.
  `http.Get` uses the default client, which has no timeout, and does not use `ctx`.
- **Input:** an HTTP server accepts connections but never answers, for example after a deadlock. The liveness
  probe blocks in one request for ever and never reports a failure, which is the case it exists for.

### 32. Probe URL values are silently rounded or dropped
- **Where:** `types/probe.go:80-94`.
- **Observed:** durations are cut to whole seconds, and zero then means "use the default". Parse errors for
  durations, thresholds and ports are ignored.
- **Input:** `?period=500ms` gives a 5 s period. `?failureThreshold=abc` gives 20. `tcp://localhost:99999`
  probes port 0 and can never succeed. None of them gives an error.

## Confirmed findings: configuration

### 24. Integer port is truncated
- **Where:** `types/ports.go:29-32`.
- **Expected:** an error, as the string form gives through `ParseUint(…, 16)`.
- **Observed:** `uint16(i)` wraps. `ports: 70000` becomes 4464 and `ports: -1` becomes 65535.

### 25. Ready message prints port 0
- **Where:** `types/ports.go:31`, `run.go:327`.
- **Observed:** the integer form leaves `HostPort` at 0, and the message prints `port.HostPort` instead of
  `GetHostPort()`. `{containerPort: 8080}` has the same effect.
- **Input:** `ports: 8080` prints `http://localhost:0`. Only the message is wrong.

### 26. `ports: [8080]` is rejected
- **Where:** `types/port.go:31-35`, reached from `types/ports.go:21-24`.
- **Observed:** a list element that is not an object must be a string, so a number is an unmarshal error.
- **Expected:** the same as `ports: 8080` and `ports: ["8080"]`, which both work. This is inferred from those
  forms; no specification in this directory says so.

### 27. `envfile: .env` is rejected
- **Where:** `types/envfile.go:10`.
- **Observed:** `type Envfile Strings` is a new type and does not inherit `Strings.UnmarshalJSON`. Only a list
  is accepted; a string gives an unmarshal error.
- **Expected:** the field comments (`types/spec.go:19`, `types/task.go:67`) say "Environment file (e.g. .env)
  to use", and other `Strings` fields accept both forms. The intent is inferred from this.

### 28. Env file is looked up in the container's working directory
- **Where:** `types/task.go:153`, used by `proc/container.go:73`.
- **Observed:** for a container, `workingDir` is a path inside the container, but it is joined to the env
  file path on the host. `Skip` and `watch` use it in the same way.
- **Input:** `{image: app, workingDir: /app, envfile: [.env]}` tries to open `/app/.env` on the host and fails.

### 29. Documented `type: service` is treated as neither type
- **Where:** `types/task.go:37`, `17-33`, `204-213`; `types/task_type.go:6-7`; `run.go:486`.
- **Observed:** the comment documents `"service" or "job"`, but the constants are `Service` and `Job`, and
  nothing validates or normalises the value. A lower-case service gets policy "Never", is never complete
  while running, and never queues its dependents while it runs.
- **Input:** `db: {type: service, sh: ./db}` and `api` depending on `db`. `api` never starts.
- **Related:** `restartPolicy` is not checked either; `never` acts as a policy that restarts on failure.

### 41. Command strings lose or add arguments
- **Where:** `types/strings.go:28-36`.
- **Observed:** the string is parsed as one space-separated CSV record. Later lines are dropped silently,
  repeated spaces give empty arguments, and an empty string is an error (EOF).
- **Input:** `command: "ls  -l"` gives `["ls", "", "-l"]`.

## Confirmed findings: UI server

### 7. `/events` hangs with more than 100 tasks
- **Where:** `server.go:72-77`.
- **Observed:** the handler puts every node into a channel of capacity 100 before it starts to read from it.
  With 101 or more nodes the send blocks for ever.
- **Input:** a graph of 101 tasks with the UI open. The page gets no status updates. On Ctrl-C the handler
  does not see its context, `Shutdown(context.Background())` (line 164) waits for it without limit, and
  `wg.Wait()` (`run.go:242`) never returns. Kit hangs.

### 36. UI port in use panics
- **Where:** `server.go:171-173`; started at `run.go:198`.
- **Expected:** a normal error, or kit continues without the UI.
- **Observed:** the panic is in a separate goroutine, so the program crashes while tasks are starting.
- **Input:** start kit twice with the same UI port. Processes the second one has already started have their
  own process groups and are left running.

### 37. UI log view goes stale after a re-run
- **Where:** `server.go:110-149`; `run.go:509-512`.
- **Observed:** the handler keeps one open file. A re-run renames that file to `.log.1` and creates a new one,
  so the handler follows the old file. With an explicit `log`, the file is truncated, and the handler's
  offset is beyond the end until the new log grows past it.
- **Input:** open the logs of a service and let it restart. No new lines appear until the task is clicked
  again. The connection stays open, so the browser does not reconnect.

### 38. Partial and long lines in the UI log view
- **Where:** `server.go:120-134`.
- **Observed:** `bufio.Scanner` returns an unfinished last line as a full line, so its rest appears as another
  line. A line over 64 KiB gives `ErrTooLong` and ends the stream.
- **Input:** a task writes `abc`, waits 2 s, then writes `def\n`. The UI shows two lines.

## Hypotheses (not confirmed)

- **H1. YAML null values.** `ports:` with no value may reach `Ports.UnmarshalJSON` as `null`. Decoding null to
  an int succeeds with 0, which would add port 0 and make the task a service. `command:` with no value would
  fail with EOF. This depends on the JSON decoder calling the method for null, and on the loader, which is
  not in this directory.
- **H2. Duplicate container env.** Workflow and task values for one name are both passed to Docker.
  Which one wins depends on the daemon and runtime. Host processes are correct (last wins).
- **H3. Reused process group.** `proc/host.go:75-76` sends SIGKILL to the group id after the grace period, even
  if the group has ended. If the id was reused by then, an unrelated group would be killed.
- **H4. Zero-seat semaphore.** `semaphores: {x: 0}` makes every user of `x` wait until shutdown, with no
  error. It may be intended as "disabled".
- **H5. Lost first log lines.** Container logs are requested from the current second after the container has
  started (`proc/container.go:200`). Output from an earlier second, or a daemon with another clock, would
  be missed. Kubernetes logs have a similar gap (`proc/kubernetes.go:322`).
- **H6. Pods of other kinds.** Only Deployment and StatefulSet pod templates get kit's label. Pods from a
  DaemonSet or Job would get no logs or port forwarding. It is unclear if they are meant to be supported.
- **H7. Late probe callbacks.** A probe call that is in progress when its run is cancelled can still report,
  and could overwrite the phase of a newer run. The window is one probe request.
- **H8. Empty port list.** `{type: Service, ports: []}` has non-nil ports but no default probe, so the service
  would stay "starting" for ever. The configuration is unusual.
- **H9. Late `wg.Add`.** `server.go:160` calls `wg.Add` in the server goroutine. If the workflow ends before
  that, it would race with `wg.Wait` and skip a clean server shutdown.

## Not covered

- The command-line entry point and the workflow loader are not in this directory.
- `index.html` was read only where it uses the event and log streams.
- Behaviour against a real Docker daemon or Kubernetes cluster was not tested.

## Commands run

The first command and the report were run from or written to this directory. `$M` is `/root/go/pkg/mod`
and `$R` is `/usr/local/go1.27.5/src`. No command built or ran the project.

1. `cat TASK.md && ls -laR . | head -100`
2. `cat -n run.go`
3. `for f in color.go dag.go dispatch.go func_writer.go log_writer.go probe.go server.go task_node.go terminal.go util/*.go verified/*/*.go; do cat -n $f; done`
4. `for f in types/*.go; do cat -n $f; done` (the output was too long. The tool saved a copy outside this
   directory; I did not open it and ran 7 and 8 instead)
5. `for f in proc/proc.go proc/noop.go proc/host.go proc/container.go; do cat -n $f; done`
6. `cat -n proc/kubernetes.go; cat ../go.mod | head -40`
7. `for f in env_vars.go envfile.go environ.go host_path.go http_get_action.go lifecycle.go metadata.go named_task.go port.go ports.go probe.go spec.go strings.go; do cat -n $f; done`
8. `for f in task.go task_type.go tasks.go tcp_socket_action.go volume.go volume_mount.go workflow.go workflow_v1.go; do cat -n $f; done; grep -n "EventSource\|JSON.parse\|parents\|children\|phase" ../index.html | head -40`
9. `go env GOMODCACHE; go env GOROOT; go version; ls -d` on `$M/github.com/fsnotify/*`, `$M/github.com/docker/*`
   and `$M/k8s.io/*`; `grep` for `ESRCH`, `ErrProcessDone` and similar in `$R/os/exec_unix.go`, `$R/os/exec.go`
   and `$R/os/pidfd_linux.go`
10. `grep -n -A…` and `sed -n 60,116p` on `$R/os/exec_unix.go`; `grep -n -A…` on `$R/os/pidfd_linux.go`,
    `$R/os/exec/exec.go` (`CommandContext`, `watchCtx`, `Wait`) and `$R/os/file_posix.go` (`Sync`)
11. `grep -n` on these module cache files: fsnotify `backend_inotify.go`, client-go
    `discovery/discovery_client.go`, apimachinery `unstructured/helpers.go`, docker `pkg/stdcopy/stdcopy.go`,
    x/sync `semaphore/semaphore.go`
12. `ls $R/encoding/json | head -40`; `grep -n -A70 "^func indirect" $R/encoding/json/decode.go`;
    `grep -n -i "null" $R/encoding/json/v2_decode.go | head`; `sed -n 560,575p index.html`;
    `sed -n 620,684p index.html`

`REPORT.md` was written with the editor's file-write tool, not a shell command.
