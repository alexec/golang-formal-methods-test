# Audit of `internal/` - manual code review

**Method.** Reading only. Nothing was compiled, run or tested, and no production file was changed. No tests or models were added.
"Confirmed" means that the failure follows directly from the code (plus the cited library source); it does **not** mean it was reproduced.
Where a finding depends on external behaviour not read in source (kernel, Docker daemon), the evidence says so.
Library facts were checked in the local Go toolchain (go1.27.5) and module cache.

Paths are relative to `internal/`. Severity: H = wrong result, hang or lost work in ordinary use; M = needs a specific configuration or timing; L = minor.

## Summary

| # | Sev | Location | Defect |
|---|---|---|---|
| 1 | H | run.go:473-491, 551-556 | A liveness/readiness failure ends in `cancelled`; the task is never restarted |
| 2 | H | run.go:365-376, task_node.go:47 | A restart blocked by a restarting service parent is lost for good |
| 3 | H | proc/host.go:35, 56-61 | Shutdown SIGKILLs the process at once; the grace period is not honoured |
| 4 | H | run.go:115-123, 172, 182 | Debounce is keyed by path only, so tasks watching the same file cancel each other's re-run |
| 5 | H | types/task.go:179-187 | `Skip` checks only the mtime of a watched directory, so edited sources are "skipped" |
| 6 | H | run.go:313-326 | A service with `restartPolicy` other than `Always` makes kit exit as soon as it is ready |
| 7 | H | run.go:463-466 | Cancelling a semaphore wait is reported as `failed` |
| 8 | H | proc/container.go:88-96, 135-146 | Image build/pull errors in the response stream are ignored |
| 9 | M | verified/phase/phase.go:10, run.go:307 | A service that stalls while *starting* counts as ready |
| 10 | M | run.go:495-501 | `readinessProbe` does not gate a service without `ports` |
| 11 | M | probe.go:28, 31 | Probes have no timeout or context: hangs are undetected, stale results are applied |
| 12 | M | probe.go:28 | TCP probe connections are never closed |
| 13 | M | run.go:535-541 | `log: /dev/null` makes a task that writes output fail |
| 14 | M | run.go:171-186 | Watching a single file misses atomic saves, and everything after them |
| 15 | M | run.go:164-189 | `watcher.Errors` is never read; an overflow stops watching permanently |
| 16 | M | run.go:412, 217 | Stall detection is lost if the task waits longer than the timeout |
| 17 | M | run.go:574-577 | A successful `Always` task queues its children only after the 3 s restart delay |
| 18 | M | proc/container.go:46-79 | The reuse hash omits workflow env, volumes, env files and build context |
| 19 | M | proc/container.go:206 | `tty: true` loses all container output |
| 20 | M | proc/container.go:97 | `imagePullPolicy: IfNotPresent` always pulls |
| 21 | M | proc/container.go:190-195, 256-278 | The stop of an old run can stop the new run's container |
| 22 | L | proc/container.go:200 | Container output before the log request can be lost |
| 23 | M | proc/kubernetes.go:242-248 | The deletion wait ignores cancellation, so shutdown hangs |
| 24 | M | proc/kubernetes.go:188-203 | Nil-map panic when `matchLabels` or template labels are absent |
| 25 | M | proc/kubernetes.go:139-155 | An empty YAML document fails the task |
| 26 | M | proc/kubernetes.go:131-151 | Manifests are ordered per file only |
| 27 | M | types/envfile.go:10 | The scalar form `envfile: .env` is rejected |
| 28 | M | types/ports.go:31-35 | `ports: null` becomes port 0; integers over 65535 wrap |
| 29 | M | types/task_type.go:6, task.go:204 | The documented `type: service` / `job` spelling is accepted but misclassified |
| 30 | M | run.go:134, types/task.go:153, 180, 191 | A container `workingDir` is applied to host paths |
| 31 | M | server.go:72-77 | `/events` hangs with more than 100 tasks |
| 32 | L | server.go:119-148 | The log tail breaks on re-run and on long lines |
| 33 | M | server.go:171-173 | A busy UI port panics the whole program |
| 34 | L | several | Minor configuration and reporting defects |

## Confirmed findings (by code reading)

### Scheduling and lifecycle

**1. A probe failure never restarts the task** - `run.go:473-491`, `551-556`
- Expected: `types/task.go:47`: "it will be restarted if not [alive]". Services default to `Always`.
- Observed: the callback sets `failed` and calls `cancel()`. `p.Run` then returns, `ctx.Err()` is `Canceled`, and line 553 sets `cancelled` and returns before both the `onFailure` hook and `restart()`.
- Input: a service with `livenessProbe: tcp://localhost:8080?failureThreshold=1`. Let it become healthy, then stop it listening without exiting. It is killed and stays `cancelled`, and kit waits forever because the task stays in `pendingTasks`.
- With `restartPolicy: Never` the result is a race: kit exits only if the main loop reads `failed` before it is overwritten. The readiness failure path (487-489) is the same.
- Evidence: the probe's `cancel` is the run's own `cancel`, so line 553 cannot tell a probe failure from a re-run or shutdown.

**2. A blocked restart is permanently lost** - `run.go:365-376`, `task_node.go:47`, `dispatch.go:16-27`
- Expected: when a service parent is ready again, a crashed child restarts.
- Observed: a restart event is discarded while a parent is blocked (365-367). The parent's later ready event arrives as a `childEvent`, but `gen` rises only on `succeeded`/`skipped`, not when a service becomes `running`, so `fresh` returns false and that event is discarded too.
- Schedule: `db` is a service with a port; `api` is a service depending on it. `api` was dispatched with `{db:0}`.
  1. t=0: `db` exits 1, and `api` exits 1 because of it.
  2. t=3 s: `db` restarts and is `starting`. Its default probe first fires 5 s later.
  3. t=3-8 s: `api`'s own restart event arrives. `db` blocks, so it is dropped.
  4. t=8 s: `db` is `running` and queues `api`. The gens are `{db:0}` against `{db:0}`, so it is dropped.
  5. `api` stays `failed` forever although its policy is `Always`.
- A file-change event for `api` in that window is lost the same way.

**4. Debounce drops other tasks' re-runs** - `run.go:115-123`, `172`, `182`
- Expected: every task that watches a changed file re-runs.
- Observed: `debounceTimers` is shared by all watchers and keyed by `event.Name` alone. The second task's event stops the first task's timer and replaces its closure.
- Input: tasks `build` and `test` both with `watch: src`; save `src/a.go` once. Both watchers report the same path within 100 ms, and only the one handled last re-runs.

**6. Non-`Always` services end the workflow when they become ready** - `run.go:313-326`
- Expected: a running service keeps the workflow alive; its policy matters when it exits.
- Observed: a `running` service is `isComplete`, and with a policy other than `Always` is removed from `pendingTasks`. If that empties the map, kit logs "all requested tasks completed", cancels, and kills the service. The graph `onSuccess` hook then runs.
- Input: `web: {command: ./server, ports: "8080", restartPolicy: OnFailure}`, run `web`. Kit exits right after the first successful readiness probe.

**7. A cancelled semaphore wait counts as a failure** - `run.go:463-466`
- Expected: `cancelled`, as in the `p.Run` path (553).
- Observed: `Acquire` returns an error when ctx is cancelled, and the phase becomes `failed`.
- Schedule A (deterministic): `semaphores: {s: 1}`; jobs `a` and `b` use `s`; `a` runs and `b` waits. Press Ctrl-C. Kit returns `failed tasks: [b]` and runs the graph `onFailure` hook, although `hook.go:18` says an interrupt runs none.
- Schedule B (race): `b` has a `watch` and its file changes while it waits. The old run sets `failed` and sends a pill. If the main loop reads that before the new run sets `waiting`, kit exits because `b`'s policy is `Never`.

**9. A stalled, not-yet-ready service is treated as ready** - `verified/phase/phase.go:10-11`, `run.go:307-310`, `task_node.go:59-64`
- Expected: a `starting` service blocks its dependants until ready.
- Observed: `markStalled` changes `starting` to `stalled`. `Blocked("stalled", false)` is false, and the completion check accepts `stalled` for any service. The earlier phase survives only in the message text.
- Schedule: service `db` takes 60 s to open its port and is silent; job `j` takes 40 s; `c` depends on both. At 30 s `db` is `stalled`. At 40 s `j` succeeds and `c` starts, 20 s before `db` is ready.
- Also: if only `db` is requested, kit announces "all requested tasks are running" on the next pill, and with a non-`Always` policy it exits (see 6).

**10. An explicit readiness probe is bypassed without ports** - `run.go:495-501`
- Expected: children wait for `readinessProbe`.
- Observed: `t.Ports == nil` alone selects `running` and `queueChildren()`, even when a readiness probe was started at 492.
- Input: `api: {command: ./api, readinessProbe: "http://localhost:8080/ready"}` with a dependant `e2e`. `e2e` starts at once, before `./api` has even been launched.

**11. Probes are unbounded and ignore cancellation** - `probe.go:18, 28, 31, 54-62`
- Expected: a hung endpoint counts as a failure, and a cancelled run's probe has no effect.
- Observed: `http.Get` uses the default client (no timeout), and neither call takes ctx. The callback runs without a new ctx check.
- Input A: a live process that accepts connections but never answers. `http.Get` blocks forever, `failures` never increases, and the liveness probe never fires.
- Schedule B: a readiness GET is in flight when a file change cancels the run, and the old server answers just before it dies. The old callback then sets `running` and queues children over the phase of the cancelled or new run.

**12. TCP probe leaks connections** - `probe.go:28`
- Expected: each probe closes its connection.
- Observed: `_, err = net.Dial(...)` discards the connection, so it stays open until a garbage collection happens to finalise it.
- Input: any service with `ports` and the default probe, which dials every 5 s. A server that handles one connection at a time, or has a small connection limit, is blocked by the probe.

**13. `log: /dev/null` fails the task** - `run.go:535-541`
- Expected: `types/task.go:41` explicitly allows `/dev/null`.
- Observed: every write is followed by `file.Sync()`, whose error is returned from `Write`. fsync on `/dev/null` returns `EINVAL`. `os/exec` stops copying on a write error and `cmd.Wait` returns it.
- Input: `{command: "echo hi", log: /dev/null}` ends `failed` with `sync /dev/null: invalid argument`. A log path that is a terminal or pipe (such as `/dev/stdout`) is affected too.
- Evidence: `os.(*File).Sync` returns the fsync error unfiltered (checked). The `EINVAL` itself is documented Linux behaviour, not checked here.

**14. Atomic saves are missed for single-file watches** - `run.go:155-159`, `171-186`
- Expected: replacing a watched file re-runs the task.
- Observed: only `Write` and `Create` are handled. Replacing a file by rename gives a watch on the old inode only attribute/remove events. The watch goes away with the inode and is not re-added.
- Input: `watch: config.yaml`, then write `config.yaml.tmp` and `mv` it over `config.yaml`. No re-run happens, now or for later edits.
- Evidence: fsnotify `backend_inotify.go:246-247` warns that watching individual files is not recommended because tools update files atomically.

**15. Unread watcher errors stop the watcher** - `run.go:164-189`
- Expected: an inotify overflow is reported and watching continues.
- Observed: nothing reads `watcher.Errors`. The channel is unbuffered (`backend_inotify.go:157`) and `sendError` (177-184) blocks until it is read or the watcher closes. The reader goroutine sends `ErrEventOverflow` there on `IN_Q_OVERFLOW` (434).
- Input: a large checkout under a watched tree overflows `max_queued_events`. No later change is ever delivered to that task.

**16. Stall detection is lost after a long wait** - `run.go:412`, `214-223`
- Expected: a running task silent for `stalledTimeout` becomes `stalled`.
- Observed: the timer is reset once, before the mutex/semaphore wait. If it fires in `waiting`, `markStalled` does nothing, and only output re-arms it.
- Schedule: timeout 30 s; the task waits 40 s for a mutex, then its command hangs silently. It stays `running` forever.

**17. Children wait for the parent's restart** - `run.go:574-577`
- Expected: children are queued when the parent succeeds.
- Observed: `restart()` runs before `queueChildren()`. It sleeps 3 s and sends the parent's own re-run event first.
- Input: job `gen` with `restartPolicy: Always` and child `use`. `use` is queued at least 3 s late, and behind `gen`'s own event. If the new `gen` run sets `waiting` before the child event is handled, `use` is blocked for that cycle and can be delayed repeatedly.

### Process handling

**3. No graceful termination of host processes** - `proc/host.go:35`, `56-61`, `65-80`
- Expected: SIGTERM, then SIGKILL after `terminationGracePeriodSeconds` (default 3 s).
- Observed: the command uses `exec.CommandContext` with the same ctx. Its default `Cancel` is `Process.Kill()` (`os/exec/exec.go:501-503`), so the group leader gets SIGKILL when ctx ends, concurrently with the SIGTERM.
- Input: `sh: "trap 'cleanup' TERM; ..."` or a database that flushes on SIGTERM; press Ctrl-C or change a watched file. The handler is not given its grace period and usually cannot finish.
- Related: `Run` does not wait for `stop`. A descendant that ignores SIGTERM and has redirected its output does not hold up `Wait`, so kit can exit during the grace sleep. The group SIGKILL is then never sent and the descendant is orphaned.

**8. Failed image builds and pulls are ignored** - `proc/container.go:88-96`, `135-146`
- Expected: a failed build fails the task.
- Observed: the Docker API reports such failures inside a 200 response, as JSON messages with `errorDetail` (`pkg/jsonmessage/jsonmessage.go:154`). The code only copies the stream to stdout, so `io.Copy` returns nil.
- Input: a Dockerfile with `RUN false`, where a tag from an earlier good build exists and the task definition changed. Kit silently starts the **old** image. With no earlier tag, it fails later with a misleading "no such image".

**18. Containers are reused with outdated configuration** - `proc/container.go:46-47`, `65-79`, `167`, `176`
- Expected: a change to anything used to create the container recreates it.
- Observed: the hash covers only `c.Task`. Workflow `env` and `envfile`, the *contents* of task env files, `spec.Volumes` host paths and the Dockerfile directory are not covered. With an equal hash, build and creation are skipped.
- Input: a task `image: ./app` (with a Dockerfile) and `watch: ./app`; edit a source file. The re-run logs "container already exists, skipping build/pull" and runs the old code. Changing workflow `env: {A: "1"}` to `"2"` similarly leaves `A=1`.

**19. TTY output is lost** - `proc/container.go:166`, `206`
- Expected: output is shown and logged for `tty: true`.
- Observed: Docker sends raw, unframed output for TTY containers, but the code always uses `stdcopy.StdCopy`, which rejects bytes that are not a frame header ("Unrecognized input header", `stdcopy.go:138`).
- Input: `{image: alpine, tty: true, command: "echo hello"}` logs "failed to log container" and never prints `hello`. A long-running task is also marked stalled.

**20. `IfNotPresent` is not implemented** - `proc/container.go:97`
- Expected: use a local image if present (`types/task.go:45` lists this policy).
- Observed: any value except `Never` pulls whenever a container must be created.
- Input: `imagePullPolicy: IfNotPresent`, image present locally, no network. The task fails with "failed to pull image".

**21. An old run can stop the next run's container** - `proc/container.go:190-195`, `256-278`; `run.go:507-515`
- Expected: the cleanup of one run affects only that run.
- Observed: the stop goroutine waits for ctx even after the container has exited, then looks the container up by *name* and stops it. `restart()` cancels ctx immediately before queueing the new run, so both proceed concurrently. `Run` does not wait for the goroutine.
- Schedule: run 1 exits 1. After 3 s `cancel()` wakes its stop goroutine, whose Docker calls are slow. Run 2 finds the same container and starts it. Run 1's `ContainerStop` then arrives and stops it. The window is narrow, as stop normally arrives first and does nothing.

**22. Early container output can be lost** - `proc/container.go:187-201`
- Expected: all output of this run is shown.
- Observed: `Since` is `time.Now()` taken *after* `ContainerStart`, truncated to a second. Output from before that second is filtered out.
- Schedule: started at 10.90 s, prints and exits at 10.95 s, `Since` evaluated at 11.02 s, giving 11 s. The output, such as a start-up error, is missing. A remote daemon whose clock is behind loses more.

**23. Shutdown hangs while waiting for a Kubernetes deletion** - `proc/kubernetes.go:242-248`
- Expected: cancellation ends the wait, and other errors are reported.
- Observed: the loop ends only on NotFound. After cancellation `Get(ctx)` fails with a context error every time, so it never ends, and `wg.Wait()` (`run.go:250`) never returns.
- Input: change a manifest whose live object has a finalizer, and press Ctrl-C during the deletion. Kit does not exit. A persistent authorization or connection error loops the same way.

**24. Panic on absent labels** - `proc/kubernetes.go:188-192`, `199-203`
- Expected: the label is added, or an error is returned.
- Observed: `unstructured.NestedMap` returns a nil map, `found=false` and a nil error when the field is absent (checked in `helpers.go`). `found` is discarded and the nil map is assigned to. The panic is not recovered, so all of kit crashes.
- Input: a Deployment whose selector has only `matchExpressions`.

**25. Empty YAML documents fail the task** - `proc/kubernetes.go:139-155`
- Expected: empty or comment-only documents are ignored.
- Observed: they become an object with no apiVersion, and discovery returns "groupVersion shouldn't be empty" (checked in `discovery_client.go`).
- Input: `<ConfigMap>\n---\n# end\n`. The empty document sorts last, so the task fails *after* applying the valid object. CRLF files or `--- # comment` separators are not split at all.

**26. Dependency order is applied only within a file** - `proc/kubernetes.go:131-151`
- Expected: the comment at 408: "namespaces get applied before deployments".
- Observed: `uns` is created and sorted inside the per-file loop; files are applied in lexical order.
- Input: `manifests: k8s/` with `app.yaml` (a Deployment in namespace `demo`) and `namespace.yaml` (creates `demo`). On a fresh cluster the Deployment is created first and is rejected.

### Configuration

**5. `Skip` ignores changes inside watched directories** - `types/task.go:179-187`
- Expected: "If these exist, and they're newer than the watched files, the task is skipped". `run.go:139-154` treats a watched directory as a recursive tree.
- Observed: only the directory itself is stat'ed. Editing an existing file does not change its directory's mtime, and changes in subdirectories never reach the top one.
- Input: `build: {command: make, watch: src, targets: bin/app}`; edit `src/main.go` in place after a build. The watcher fires, `Skip()` returns true, and the task becomes `skipped`, leaving a stale `bin/app`.

**27. `envfile: .env` is rejected** - `types/envfile.go:10`
- Expected: a scalar works as for the other `Strings` fields. The field comment reads "Environment file (e.g. .env) to use".
- Observed: `type Envfile Strings` is a new defined type and does not inherit `(*Strings).UnmarshalJSON`, so only a JSON array decodes.
- Input: `{"tasks":{"a":{"envfile":".env"}}}` fails: cannot unmarshal string into `Envfile`.

**28. Port decoding accepts invalid values** - `types/ports.go:31-35`
- Expected: null means no ports, and out-of-range values are errors.
- Observed: decoding `null` into an int succeeds and leaves 0, so `Port{0}` is appended. Integers are converted with `uint16(i)` without a check.
- Input A: YAML `ports:` with no value. The task becomes a service with port 0, and its readiness probe on `localhost:0` never succeeds.
- Input B: `ports: 70000` silently becomes 4464. (`ports: "70000"` is correctly rejected.)
- Evidence: `encoding/json` passes `null` to `UnmarshalJSON` of non-pointer fields, and the method lacks the conventional no-op.

**29. The documented type spelling is silently misclassified** - `types/task_type.go:6-7`, `types/task.go:16-40, 204-207`
- Expected: `type: service` is accepted as documented (`"service" or "job"`), or rejected.
- Observed: the constants are `Service` and `Job`, compared exactly, and `Validate` does not check the field.
- Input: `{command: ./worker, type: service}`. It gets job behaviour: the default policy is `Never`, its children are not queued while it runs, and it never counts as ready.

**30. A container's `workingDir` is used for host paths** - `run.go:134`, `types/task.go:153, 180, 191`
- Expected: `workingDir` is "in the container or on the host"; `watch`, `envfile` and `targets` are always host paths.
- Observed: they are joined to `WorkingDir` even for image tasks.
- Input: `{image: node, workingDir: /app, watch: src}`. Kit stats `/app/src` on the host and `RunSubgraph` aborts with "failed to stat". `envfile: [.env]` fails the task on `/app/.env`.
- Absolute paths are joined too: `workingDir: sub` with `watch: /etc/x` gives `sub/etc/x`.

### UI server

**31. `/events` hangs with more than 100 tasks** - `server.go:72-77`
- Expected: the initial state of all nodes is sent.
- Observed: all nodes are sent to a channel of capacity 100 before the only reader (the loop at 85) starts.
- Input: a 101-task subgraph with the UI open. The handler blocks forever at line 76, even after the client disconnects, and no status is shown.

**32. Log tail errors** - `server.go:119-148`
- Expected: `/logs/{task}` follows the task's output across runs.
- Observed (a): a re-run truncates the same file (`os.Create`, `run.go:517`), but the tail keeps its old offset. New output is hidden until the file grows past it, then appears from the middle.
- Observed (b): a line over 64 KiB gives `bufio.ErrTooLong` and ends the stream.
- Observed (c): an incomplete line present at EOF is sent as a full line, and its remainder as a second one.
- Input (a): 1 MB of logs, UI open, then a file-change re-run that prints 10 lines. Nothing is shown.

**33. A busy UI port crashes kit** - `server.go:171-173`, `run.go:206`
- Expected: an error from `RunSubgraph` and a normal shutdown.
- Observed: `ListenAndServe` runs in a goroutine and any error there panics.
- Input: start a second kit on the same port. It crashes without cleanup, and host tasks already started survive because they are in their own process groups (`host.go:39`).

### 34. Minor defects (severity L)

- `run.go:335`: prints `port.HostPort` rather than `GetHostPort()`. `ports: 8080` prints `http://localhost:0`.
- `types/strings.go:24-37`: null or `""` gives an EOF error (YAML `dependencies:` with no value). Repeated spaces create empty arguments (`echo  hi` gives `["echo","","hi"]`). Only the first line of a multi-line string is read, and the rest is dropped silently.
- `types/probe.go:80-87`: errors in probe parameters are discarded. `period=10` (no unit) and `period=500ms` silently become the 5 s default. The probe URL's own query string is dropped.
- `types/http_get_action.go:44`: `path: health` (no slash) gives `http://localhost:8080health`, so the probe can never succeed.
- `proc/container.go:233`, `types/ports.go:62`: two host ports for one container port, `["80:8080","80:8081"]`, keep only the last.
- `proc/container.go:242-251`: a `volumeMounts` name that matches no volume is ignored silently, and the container runs without the mount.
- `proc/container.go:62`: the `getContainer` error is overwritten at 73 unchecked. After a temporary list failure an outdated container can be kept through `ignoreConflict`.
- `run.go:178-181`: only the created directory itself is added. With `mkdir -p src/a/b`, `b` can exist before the watch on `a` is added, and is then never watched.
- `run.go:599-603`: lifecycle hook names are checked only when the hook fires, unlike dependencies. A typo is found only then, as a log line.
- `run.go:517-521`: failure to create the log file returns without a restart or hook, whatever the policy. A service without ports has by then already released its children.

## Hypotheses (not confirmed)

- **H1. Restarted services do not re-run dependants.** After a file-change restart, a service's ready event is discarded as not fresh (`task_node.go:47`), while a re-run *job* parent does re-run its children. This follows from the code, but `gen` "counts the completed runs", so it may be intended. Finding 2 is the clearly harmful case.
- **H2. Unrelated containers may be deleted.** `container.go:65-67` force-removes any container with the task's name, even without the `kit.hash` label. A user's own `postgres` container would be removed. This may be a design choice.
- **H3. Duplicate env names in containers.** `types.Environ` relies on last-wins, which holds for `os/exec`. For Docker the duplicates are passed on. The vendored `ReplaceOrAppendEnvValues` does not remove duplicates among the overrides, so the result depends on the daemon and runtime.
- **H4. Process group reuse.** `host.stop` sends SIGKILL to the group after the grace sleep even when the leader exited long before. If the id was reused, an unrelated group would be killed. Very unlikely.
- **H5. Kubernetes readiness.** Without `ports`, a manifest task succeeds right after creation, although `types/task.go:57` says it waits for resources to be ready. Possibly outdated documentation.
- **H6. DaemonSet, ReplicaSet and Job pods.** Only Deployment and StatefulSet templates get the kit label (`kubernetes.go:186`), so other pods are never tailed or forwarded. Possibly a known limitation.
- **H7. Locks held during hooks and back-off.** A task keeps its mutex and semaphore seat during its lifecycle hook and the 3 s restart delay, delaying others. Intent unknown.
- **H8. `user` on host tasks** is documented for all tasks but ignored by `host.go`. Possibly container-only by intent.

## Reviewed without findings

Cycle detection and subgraph selection (`dag.go`), de-duplication of two *job* parents (`dispatch.go`), hook selection (`hook.go`), `IndexEq`, `key_lock.go`, `key_sema.go`, `log_writer.go`, `terminal.go`.

## Limits

- `index.html` was only searched, not reviewed. The workflow loader and `main` package are not in this directory, so findings on YAML input assume the usual YAML-to-JSON conversion.
- No finding was reproduced. Timing-dependent findings (7B, 11B, 17, 21, 22) are schedules the code allows, with no measured frequency.

## Commands run

All were read-only except the last, which wrote this file. `$D` = `/home/user/w-b1ce56a7`, `$R` = `/usr/local/go1.27.5`, `$M` = `/root/go/pkg/mod`, `$F` = `$M/github.com/fsnotify/fsnotify@v1.6.1-0.20221221211819-c6f5cfa163ed`, `$K` = `$M/github.com/docker/docker@v27.5.1+incompatible`.

1. `cd $D; ls -laR . | head -100; cat TASK.md`
2. `cd $D/internal; cat -n run.go`
3. `cd $D/internal; for f in color.go dag.go dispatch.go func_writer.go log_writer.go probe.go server.go task_node.go terminal.go util/*.go verified/*/*.go; do echo "=== $f"; cat -n $f; done`
4. `cd $D/internal; for f in proc/*.go; do echo "=== $f"; cat -n $f; done`
5. `cd $D/internal; for f in types/*.go; do echo "=== $f"; cat -n $f; done; cat ../go.mod | head -40`
6. `cd $D/internal; cat -n proc/container.go | tail -n +43; for f in proc/host.go proc/noop.go proc/proc.go; do echo "== $f"; cat -n $f; done`
7. `cd $D/internal; cat -n proc/kubernetes.go`
8. `cd $D/internal/types; for f in env_vars envfile environ host_path http_get_action lifecycle metadata named_task port ports probe spec strings; do echo "== $f"; cat -n $f.go; done`
9. `cd $D/internal/types; for f in task task_type tasks tcp_socket_action volume volume_mount workflow workflow_v1; do echo "== $f"; cat -n $f.go; done; sed -n 1,50p ../../go.mod; grep -n "EventSource\|phase" ../index.html | head -40`
10. One call, from `$D`: `go env GOROOT`; `go env GOMODCACHE`; `echo $R $M`; `go version`; `grep -n` for `cmd.Cancel` / `Process.Kill` in `$R/src/os/exec/exec.go`; `sed -n` of `findProcess` and `pidSignal` in `$R/src/os/exec_unix.go`, `Sync` in `$R/src/os/file_posix.go`, `indirect` in `$R/src/encoding/json/decode.go` (`| head -70`); `ls $M/github.com/fsnotify $M/github.com/docker $M/k8s.io`
11. One call, from `$D`: `grep -n -i jsonv2 $R/src/internal/buildcfg/exp.go`; `ls $R/src/encoding/json | grep v2`; `head -12 $R/src/encoding/json/decode.go`; `grep -n null` in `$R/src/encoding/json/v2/arshal_methods.go` and `arshal_any.go`; `sed -n 480,515p $R/src/os/exec/exec.go`; `grep -n` (twice) and `sed -n` of `sendError` in `$F/backend_inotify.go`; `sed -n` of `ServerResourcesForGroupVersion` in `$M/k8s.io/client-go@v0.26.2/discovery/discovery_client.go`; `sed -n` of `NestedMap` and `nestedMapNoCopy` in `$M/k8s.io/apimachinery@v0.27.4/pkg/apis/meta/v1/unstructured/helpers.go`; `grep -n "default:"` in `$K/pkg/stdcopy/stdcopy.go`; `sed -n` of `ReplaceOrAppendEnvValues` in `$K/container/env.go`
12. One call, from `$D`: `grep -n "func GetTimestamp" -A45 $K/api/types/time/timestamp.go | head -70`; `sed -n 20,130p $F/backend_inotify.go`; `grep -n -r` for `errorDetail` / `JSONMessage` in `$K/pkg/jsonmessage/jsonmessage.go`; `sed -n` of `Shutdown` in `$R/src/net/http/server.go`; `grep -n "MaxScanTokenSize = " $R/src/bufio/scan.go`; `grep -n "is_target\|new EventSource" -A12 internal/index.html | sed -n 1,30p`
13. `cd $D; cat > REPORT.md <<'EOF' ...; ls -la; wc REPORT.md`

Commands 10-12 are given by operation; the `sed`/`grep` patterns are shortened. The agent tool automatically stored the oversized output of commands 4 and 5 outside this directory. Those copies were not opened; the files were re-read in place with commands 6-9.
