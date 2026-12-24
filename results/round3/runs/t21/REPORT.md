# Audit of `internal/`: scheduling, task lifecycle, process handling, configuration

**Method:** manual code review only. Nothing was built or run, no tests or models were added, and no production file was changed.
"Confirmed" means the full path was traced in this source (and, where noted, in the pinned dependency or Go standard library source). It does not mean the defect was reproduced.
Interleavings are marked "schedule". Paths are relative to this directory; `run.go` means `internal/run.go`.

## Summary

| # | Severity | Location | Defect |
|---|---|---|---|
| 1 | High | `task_node.go:44-49,66-75` | Stale `stalledFrom` lets later output overwrite a newer phase: failure lost, or children never start |
| 2 | High | `run.go:561,601-605` | Lifecycle hook that shares its task's mutex self-deadlocks |
| 3 | High | `run.go:87-92`, `dag.go:80-87` | Declared dependencies are dropped, so a task starts while a direct dependency is down |
| 4 | High | `run.go:470-486,549-552` | A failed probe ends as "cancelled": no restart, no hook, exit status 0 |
| 5 | High | `run.go:503-511` + probes | A probe that fails during the 3 s restart delay cancels the restart |
| 6 | High | `proc/host.go:35,56-61` | Host processes get SIGKILL at once; the grace period is ineffective |
| 7 | High | `proc/container.go:78-79` | A changed image directory is never rebuilt after the first run |
| 8 | High | `proc/container.go:94,141` | Image build and pull errors in the response stream are ignored |
| 9 | Medium | `run.go:557-561,429` | Child runs twice when a parent's hook is slow |
| 10 | Medium | `run.go:570-573` | Children of an `Always` job are delayed 3 s and can be blocked by its next run |
| 11 | Medium | `run.go:302-312` | Kit exits as soon as a non-`Always` service is ready |
| 12 | Medium | `run.go:459-462` | Cancelled semaphore wait is reported as a failure |
| 13 | Medium | `run.go:492-497` | Readiness probe is bypassed for a service without ports |
| 14 | Medium | `probe.go:45-57` | One transient probe failure restarts all dependents |
| 15 | Medium | `probe.go:27,30` | Probes have no timeout or cancellation, and TCP connections are not closed |
| 16 | Medium | `run.go:112,130-142,164` | `watch: .` makes a task re-run itself for ever through `logs/` |
| 17 | Medium | `run.go:165,173-177` | New directories are left unwatched (shared debounce timer, no recursion) |
| 18 | Medium | `run.go:158-182` | `watcher.Errors` is never read, so one error stops watching permanently |
| 19 | Medium | `types/task.go:177-184,207-219` | A stale target directory counts as up to date |
| 20 | Medium | `proc/container.go:46-47,78` | Workflow env, envfile and volume changes do not recreate the container |
| 21 | Medium | `proc/container.go:206` | All output is lost with `tty: true` |
| 22 | Medium | `proc/kubernetes.go:188-203` | Nil-map panic on a valid Deployment |
| 23 | Medium | `proc/kubernetes.go:242-248` | Delete wait ignores cancellation, so shutdown hangs |
| 24 | Medium | `types/task.go:17-33,222` | `type` is not validated; lower-case values break scheduling |
| 25 | Medium | `server.go:171-173` | UI port in use panics the whole process |
| 26-35 | Low | see below | Configuration parsing, UI and Kubernetes details |

## Confirmed findings

### 1. Stale `stalledFrom` lets later output overwrite a newer phase
`internal/task_node.go:44-49` (`setStatus`), `:66-75` (`unstall`); used at `run.go:522-530`.

- **Expected:** output restores the earlier phase only while the task is `stalled`.
- **Observed:** `markStalled` sets `stalledFrom`. `setStatus` never clears it, and `unstall` tests only `stalledFrom != ""`, not `Phase == "stalled"`. The next output therefore replaces whatever phase is current.
- **Input A, failure lost:** job `sh: "sleep 31; exit 1"`, `lifecycle.onFailure: notify`, where `notify` is `sh: echo failed`.
  1. At 30 s the job is `stalled` (`stalledFrom=running`). At 31 s it is `failed`.
  2. The main loop sees `failed` with policy `Never` and calls `cancel()` (`run.go:291-293`).
  3. The hook writes through the same `out`/`buf` (`run.go:561`), so `unstall` sets the phase to `running`.
  4. After `wg.Wait`, `failures` is empty (`run.go:249-261`). `RunSubgraph` returns `nil` and the graph `onFailure` hook does not run.
- **Input B, children never start:** the same with `sleep 31` succeeding, an `onSuccess` hook that prints, and a requested child job. The hook output changes `succeeded` to `running`. `queueChildren` runs next, but `parent.blocked()` is true for a running job, so the child event is dropped (`run.go:354-361`) and kit waits for ever.
- **Input C, service regresses:** a service with ports is silent for 30 s while `starting`, then becomes ready (`running`). Its next output sets it back to `starting`. The probe callback fires only when `successes == threshold`, so the phase stays `starting` and dependents are blocked.

### 2. Lifecycle hook that shares its task's mutex self-deadlocks
`internal/run.go:561` with `:446-453` and `:601-605`.

- **Expected:** the hook runs after the task finishes.
- **Observed:** the task goroutine calls the hook while it still holds the task's mutex; the unlock is a `defer` at line 452. The hook locks the same non-reentrant `sync.Mutex` in the same goroutine.
- **Input:** `a: {sh: "true", mutex: db, lifecycle: {onSuccess: b}}`, `b: {sh: "echo b", mutex: db}`.
- **Result:** `mu.Lock()` never returns and `wg.Done` is never called, so shutdown also hangs at `wg.Wait()` (`run.go:245`). An interrupt does not help, because the lock does not observe a context.

### 3. Declared dependencies are dropped
`internal/run.go:87-92`, `internal/dag.go:78-87`.

- **Expected:** a task starts only if every declared dependency is satisfied at that time (comment at `run.go:350`).
- **Observed:** a direct edge `a -> c` is removed when `a -> b -> c` exists. The start check reads only `subgraph.Parents`, so `a` is never checked for `c`. The reduction keeps ordering but not current state: `b` stays `succeeded` after `a` fails or restarts.
- **Input:** `a` is a service, `b` is a job with `dependencies: [a]`, `c` is a job with `dependencies: [a, b]`.
- **Schedule 1:** `a` becomes ready and `b` starts; `a` crashes (`failed`, waiting 3 s to restart); `b` succeeds; `c` starts with `a` down. With the declared edge, `a.blocked()` is true and `c` waits.
- **Schedule 2:** all have run once. A watched file of `a` changes and `a` is re-running; a watched file of `c` then changes. `c` starts because only `b` is checked.
- The removed edge is also absent from the DAG shown in the UI.

### 4. A failed probe ends as "cancelled"
`internal/run.go:470-486`, `:547-552`.

- **Expected:** "A probe to check if the task is alive, it will be restarted if not" (`types/task.go:47`, `types/probe.go:11`).
- **Observed:** the callback sets `failed` and calls `cancel()`, which cancels the run context. When `p.Run` returns, `ctx.Err()` is `Canceled`, so the code sets `cancelled` and returns before both the `onFailure` hook and `restart()`.
- **Input A:** service with the default policy `Always`, `livenessProbe: "tcp://localhost:8080?period=1s&failureThreshold=1"`, and a server that stops listening but does not exit. It is killed and never restarted. Kit stays up without it.
- **Input B:** the same with `restartPolicy: Never`. The main loop may see `failed` and cancel kit, but the phase is `cancelled` when failures are collected, so kit returns `nil`.
- The same path applies to a failed readiness probe.

### 5. A probe that fails during the restart delay cancels the restart
`internal/run.go:503-511`, `:554-567`; `internal/probe.go:20-59`.

- **Expected:** a crashed service restarts after 3 s.
- **Observed:** the probe loops keep running after `p.Run` returns, because the run context is cancelled only at the end of `restart()` or of the goroutine. If a failure threshold is reached in that window, the callback calls `cancel()`, and `restart()` takes its `<-ctx.Done()` branch without queuing the task.
- **Input:** service that crashes at any time, `livenessProbe` with `periodSeconds: 1, failureThreshold: 1`.
- **Schedule:** crash at t=0; the probe fails by about t=1 s; the restart due at t=3 s is abandoned. The service stays `failed`. A slow `onFailure` hook widens the window.

### 6. Host processes get SIGKILL at once
`internal/proc/host.go:35`, `:56-61`, `:65-81`.

- **Expected:** SIGTERM, then SIGKILL after `terminationGracePeriodSeconds` (default 3 s).
- **Observed:** the command is made with `exec.CommandContext` and `cmd.Cancel` is not replaced. The Go source (`os/exec/exec.go:492-503`) shows that the default cancel is `Process.Kill()`. On cancellation the leader is SIGKILLed at the same moment that `stop` sends SIGTERM to the group.
- **Input:** `command: ./server` with a SIGTERM handler that takes 1 s to flush, `terminationGracePeriodSeconds: 30`, then Ctrl-C or a watched-file change. The handler is cut off.
- **Related effect:** `Run` does not wait for the `stop` goroutine. A child that ignores SIGTERM and has redirected its output does not hold the pipes open, so `cmd.Wait` returns immediately. At shutdown kit can exit before the delayed group SIGKILL and leave that child running. On a re-run, the new instance can start while the old child still holds its port.

### 7. A changed image directory is never rebuilt
`internal/proc/container.go:46-47`, `:62-80`.

- **Expected:** re-running a task whose `image` is a Dockerfile directory uses the current sources.
- **Observed:** containers are stopped, not removed (`:256-283`). The hash covers only the task's JSON. On the next run the container exists with the same hash, so the build is skipped and the old container is started.
- **Input:** `app: {image: ./app, watch: ./app, ports: "8080"}`. Edit `app/main.go`: the log shows "re-running", then "container already exists, skipping build/pull", and the old code runs. Restarting kit does not help.

### 8. Image build and pull errors in the stream are ignored
`internal/proc/container.go:88-96`, `:135-146`.

- **Expected:** a failed build or pull fails the task.
- **Observed:** Docker returns HTTP 200 and reports later errors as JSON messages (`errorDetail`) in the body. The code only copies the body to stdout and checks the copy error.
- **Input:** a Dockerfile with `RUN false`, no existing container, and an image from an earlier build tagged with the task name. The build fails, but kit creates a container from the old image and can report success. Without an old image, the user gets an unrelated "no such image" error from container creation.

### 9. Child runs twice when a parent's hook is slow
`internal/run.go:557-573`, `:428-437`, `:364-372`; `internal/dispatch.go:16-27`.

- **Expected:** one child run for one completion of each parent (the purpose of `dispatches`).
- **Observed:** a parent becomes `succeeded` at line 557, but its `gen` is incremented only in `queueChildren`, after the hook. In between, the parent does not block children although its generation is old.
- **Schedule:** `c` depends on jobs `a` and `b`; `a` has an `onSuccess` hook that takes 5 s.
  1. `a` succeeds and its hook starts. `b` succeeds and queues `c`.
  2. `c` starts, recorded with `{a:0, b:1}`.
  3. The hook ends, `a.gen` becomes 1 and `a` queues `c`. `fresh` is true, so the running `c` is cancelled and started again.

### 10. Children of an `Always` job are delayed and can be blocked
`internal/run.go:570-573`.

- **Expected:** children are queued when the job succeeds.
- **Observed:** `restart()` runs first. It waits 3 s and queues the job itself; `queueChildren()` comes after.
- **Input:** `gen: {sh: ./gen, restartPolicy: Always}` and `use: {dependencies: gen}`. `use` always starts at least 3 s late.
- **Schedule:** the main loop handles the restart event and creates the new run. The old run queues `use` and releases `node.mu`. The new run sets `waiting` before the main loop reads the child event, so `use` is blocked and the event is dropped. This can repeat in every cycle.

### 11. Kit exits as soon as a non-`Always` service is ready
`internal/run.go:302-312`, `:316-321`.

- **Expected:** a requested service keeps running; its restart policy applies only when it stops.
- **Observed:** a `running` service counts as complete and, unless its policy is `Always`, is removed from `pendingTasks`. When that is empty, kit logs "all requested tasks completed" and cancels everything.
- **Input:** `web: {command: ./web, ports: "8080", restartPolicy: OnFailure}`, requested alone. Kit kills it on the first successful readiness probe.

### 12. Cancelled semaphore wait is reported as a failure
`internal/run.go:459-462`.

- **Expected:** a run cancelled while it waits ends as cancelled.
- **Observed:** any `Acquire` error, including `context.Canceled`, sets `failed`.
- **Input A:** `semaphores: {s: 1}` and two long jobs with `semaphore: s`. Press Ctrl-C while one waits: it is listed under "failed tasks", the graph `onFailure` hook runs and an error is returned.
- **Input B (schedule):** a watched file of the waiting job changes. The old run sets `failed` and sends a poison pill. If the main loop handles that before the new run sets `waiting`, it sees `failed` with policy `Never` and stops the whole workflow.

### 13. Readiness probe is bypassed for a service without ports
`internal/run.go:491-497`.

- **Expected:** with an explicit `readinessProbe`, dependents wait for it.
- **Observed:** only `t.Ports` is tested. Without ports the task becomes `running` and queues its children immediately.
- **Input:** `db: {sh: ./start-db, readinessProbe: "tcp://localhost:5432"}` and a dependent `migrate`. `migrate` starts before `db` listens. When the probe later succeeds, `queueChildren` runs again and `migrate` is cancelled if still running, and run a second time.

### 14. One transient probe failure restarts all dependents
`internal/probe.go:45-57`; `internal/run.go:480-482`.

- **Expected:** a failure below `failureThreshold` changes nothing (`types/probe.go:21-24`).
- **Observed:** one failure resets `successes` to 0. The next success makes it equal the threshold (default 1) again, so the ready callback fires, `gen` is incremented and children are queued as fresh runs.
- **Input:** default readiness probe (`failureThreshold` 20) with results ok, fail, ok. Every running dependent is cancelled and restarted although the service was never unready.

### 15. Probes have no timeout or cancellation
`internal/probe.go:27`, `:30`.

- **Expected:** a hung service fails its liveness probe, and a probe result applies only to its own run.
- **Observed:** `http.Get` uses the default client, which has no timeout, and does not use `ctx`.
- **Input:** a server that accepts connections but never answers. The loop blocks in the first `Get`, `failures` stays 0 and the task is never declared dead.
- The callback does not check `ctx` either. A request in flight when the run is cancelled can set the phase of the next run of the same node.
- `net.Dial` discards the connection without `Close`. Each TCP probe leaves a socket open until garbage collection, which can occupy a server that handles one connection at a time.

### 16. `watch: .` makes a task re-run itself for ever
`internal/run.go:112`, `:130-142`, `:164-169`, `:513`, `:531`.

- **Expected:** kit's own log files do not trigger tasks.
- **Observed:** `logs/` is created before the watchers, and the directory walk adds every subdirectory without exclusions. Creating, truncating or writing `logs/<task>.log` produces the Create/Write events that trigger a re-run.
- **Input:** `build: {sh: "echo hi", watch: "."}` plus any task that keeps kit running. Each run writes its log and is queued again after 100 ms.

### 17. New directories are left unwatched
`internal/run.go:162-181`.

- **Expected:** every new subdirectory is watched.
- **Observed:** `watcher.Add` runs inside the debounce callback, and any later Write or Create within 100 ms stops that timer. Also, only the created directory is added, not what is already inside it.
- **Input:** `mkdir src/a src/b`: only the last one is added. `mkdir -p src/x/y`: `src/x/y` is not added. Later edits in those directories do not trigger the task.

### 18. `watcher.Errors` is never read
`internal/run.go:158-182`.

- **Expected:** a watcher error is logged and watching continues.
- **Observed:** in the pinned fsnotify version, `sendError` (`backend_inotify.go:177-184`) blocks until someone reads `Errors` or the watcher is closed. It is called for queue overflow (`:434-435`) from the read loop. Nothing in `run.go` receives from `Errors`.
- **Input:** a branch switch that overflows the inotify queue. The read loop blocks, and that task never sees another file event.

### 19. A stale target directory counts as up to date
`internal/types/task.go:172-187`, `:207-219`.

- **Expected:** a task is skipped only if its targets are newer than the watched files (`:83`).
- **Observed:** `modTime` returns the newest time in a tree. That is correct for sources, but `Skip` also uses it for targets, where the oldest matters. One new file hides stale ones.
- **Input:** `js: {watch: src/js, targets: dist}` and `css: {watch: src/css, targets: dist}`. Edit `src/js/a.js`, then let `css` write `dist/a.css`, then start `js`. `dist` looks newer than the source, so `js` is skipped with an old `dist/a.js`.

### 20. Workflow-level changes do not recreate the container
`internal/proc/container.go:46-47`, `:73-79`, `:163-178`.

- **Expected:** a configuration change that affects the container recreates it.
- **Observed:** the hash covers only `c.Task`. It excludes workflow `env`, workflow `envfile` and `volumes`, and the contents of any envfile. With an unchanged hash, `ContainerCreate` conflicts, the conflict is ignored and the old container starts.
- **Input:** run once with workflow `env: {LEVEL: info}`, change it to `debug`, and run again. The container still has `LEVEL=info`.

### 21. All output is lost with `tty: true`
`internal/proc/container.go:166`, `:206`.

- **Expected:** the output is logged.
- **Observed:** with a TTY, Docker sends a raw stream without multiplexing headers (documented in the pinned client, `container_logs.go:19-21`). `stdcopy.StdCopy` expects headers and returns "Unrecognized input header". The code logs that and continues without output.
- **Input:** `{image: alpine, tty: true, command: "echo hello"}`.

### 22. Nil-map panic on a valid Deployment
`internal/proc/kubernetes.go:188-192`, `:199-203`.

- **Expected:** the label is added, or an error is returned.
- **Observed:** `unstructured.NestedMap` returns a nil map and a nil error if the field is absent (`helpers.go:184-188`). The `found` result is ignored and the code writes to the map.
- **Input:** a Deployment whose selector uses only `matchExpressions`. The panic is in a task goroutine with no `recover`, so kit crashes and leaves its other processes running.

### 23. Delete wait ignores cancellation
`internal/proc/kubernetes.go:242-248`.

- **Expected:** shutdown stops the wait.
- **Observed:** the loop ends only on `IsNotFound`. After cancellation, `Get(ctx)` returns a context error for ever, so `Run` never returns and `wg.Wait()` blocks shutdown. Permanent errors such as Forbidden also loop.
- **Input:** a changed manifest for a resource with a pending finalizer; press Ctrl-C while kit waits.

### 24. `type` is not validated
`internal/types/task.go:17-33`, `:222-225`; `internal/types/task_type.go:6-7`; `internal/task_node.go:125`.

- **Expected:** the documented values `"service"` and `"job"` (`types/task.go:37`) work, or are rejected.
- **Observed:** the constants are `Service` and `Job`, and comparison is case-sensitive.
- **Input A:** `type: service` without ports. It is not a `Service`, so it runs as a job: it is never complete and its children are never queued.
- **Input B:** `type: job` on `a`; `c` depends on `a` and `b`. `Blocked(..., isJob=false)` lets a running `a` pass, so `c` starts when `b` ends, before `a` has finished.
- A caller outside `internal/` could validate against a schema. That code is not in the audited tree.

### 25. UI port in use panics the whole process
`internal/server.go:171-173`; `internal/run.go:201`.

- **Expected:** a returned error and an orderly shutdown.
- **Observed:** `StartServer` runs in its own goroutine and panics on a listen error. Host tasks have their own process groups (`host.go:39-41`), so any that have started are orphaned.
- **Input:** start two kit instances with the same UI port.

### Low severity

26. **`imagePullPolicy: IfNotPresent` acts like `Always`** (`proc/container.go:97`). Only `Never` is distinguished. Input: image present locally, registry unreachable, no existing container. Expected: the local image is used. Observed: the task fails at the pull.
27. **Port numbers are truncated** (`types/ports.go:31-33`). `ports: 70000` becomes 4464 through `uint16(i)`, while the string `"70000"` is rejected. Expected: both are rejected.
28. **Wrong URL in the "all requested tasks are running" message** (`run.go:330`). It uses `port.HostPort`, not `GetHostPort()`. Input `ports: 8080` prints `http://localhost:0`.
29. **String lists are parsed incorrectly** (`types/strings.go:28-36`). Only one CSV record is read, so `args: "a\nb"` silently drops `b`. Repeated or trailing spaces give empty elements: `command: "echo  hi"` becomes `["echo","","hi"]`, and `watch: "src "` also watches the whole working directory.
30. **Probe strings lose settings** (`types/probe.go:80-87`). Parse errors are discarded and durations are cut to whole seconds, so `?period=500ms` and `?period=abc` both become the 5 s default. Any other query, for example `/health?full=1`, is dropped from the request (`http_get_action.go:43-45`).
31. **A probe without an action panics kit** (`probe.go:41-42`). Input `livenessProbe: {initialDelaySeconds: 5}` passes `Validate` and then panics in a goroutine.
32. **`/events` hangs with more than 100 tasks** (`server.go:72-77`). The handler fills a channel of capacity 100 before anything reads from it, so the send for node 101 blocks for ever.
33. **UI log tail stops after a re-run** (`server.go:110-149`; `run.go:513`). `os.Create` truncates the log while the reader keeps its old offset, so new lines are missing until the file grows past that offset.
34. **Empty YAML documents fail** (`proc/kubernetes.go:139-155`). A trailing `---` line or a comment-only document gives an object without `apiVersion`, and the pinned client returns "groupVersion shouldn't be empty". Expected: the document is ignored.
35. **Watching a single file can stop after an atomic save** (`run.go:146-150`). An editor that saves by renaming over the file removes the watched inode. No Write or Create event for the new file arrives on a file-level watch. The fsnotify source recommends watching the parent directory (`backend_inotify.go:247-254`).

## Hypotheses (not confirmed)

- **Old container stop hits the new run** (`proc/container.go:190-195`, `:256-276`). After a normal exit, the old run's `stop` goroutine starts at `cancel()` and finds the container by name. If it is delayed until the replacement has started, it stops the replacement. The code allows this order; whether it occurs depends on Docker API timing.
- **Container left running** (`proc/container.go:187-195`). If the context is cancelled while `ContainerStart` is in flight, the daemon may start the container although the client returns an error. The `stop` goroutine is not registered yet.
- **Duplicate Kubernetes log tails and port-forwards** (`proc/kubernetes.go:306-311`, `:346-351`). `Load` then `Store` is not atomic (`LoadOrStore` would be), so two quick pod updates can both pass the check. The impact was not established.
- **Manifest order across files** (`proc/kubernetes.go:131-148`). Sorting is per file, so a Namespace in `z.yaml` is created after the resources in `a.yaml`. This may be intended.
- **Manifests task does not wait for readiness** (`proc/kubernetes.go:263-265`). `types/task.go:57` says it waits, but without `ports` it returns after creating the resources. The comment may be out of date.
- **Host paths use a container's `workingDir`** (`run.go:125`; `types/task.go:153,198,209`). For a container with `workingDir: /app`, `watch`, `targets` and `envfile` are resolved under `/app` on the host. The intended rule is not documented.
- **Zero-size semaphore** (`util/key_sema.go:22-27`). `semaphores: {s: 0}` makes its tasks wait for ever without an error. It may be meant as "disabled".
- **Silently ignored settings.** `user` has no effect on host tasks (`proc/host.go`), and a volume mount that names an unknown volume is dropped (`proc/container.go:242-252`). Neither gives a warning.

## Limits

- No finding was reproduced. Docker, Kubernetes and inotify behaviour is taken from the pinned sources and general knowledge of those APIs. In particular, finding 8 relies on general knowledge of the Docker stream format.
- The CLI entry point and the configuration loader are outside `internal/` and are not in the audited tree. `index.html` was not reviewed.
- Two source listings were too long for the tool output, and the tool harness saved copies outside this directory by itself. Those copies were not opened; the files were listed again in smaller parts.

## Commands run

Shell loops are shown as they were run. `$M` is `/root/go/pkg/mod` and `$R` is `/usr/local/go`.

1. `cd /home/user/w-2e4bb155; cat TASK.md; ls -laR . | head -100`
2. `cd /home/user/w-2e4bb155/internal; cat -n run.go; cat -n dag.go; cat -n task_node.go`
3. `cd /home/user/w-2e4bb155/internal; for f in dispatch.go color.go func_writer.go log_writer.go probe.go server.go terminal.go util/*.go verified/*/*.go; do echo "=== $f"; cat -n $f; done`
4. `cd /home/user/w-2e4bb155/internal; for f in types/*.go; do echo "=== $f"; cat -n $f; done`
5. `cd /home/user/w-2e4bb155/internal; for f in proc/*.go; do echo "=== $f"; cat -n $f; done; cat ../go.mod | head -40`
6. `cd /home/user/w-2e4bb155/internal/types; for f in env_vars envfile environ host_path http_get_action lifecycle metadata named_task port ports probe spec strings; do echo "=== $f"; cat -n $f.go; done`
7. `cd /home/user/w-2e4bb155/internal/types; for f in task task_type tasks tcp_socket_action volume volume_mount workflow workflow_v1; do echo "=== $f"; cat -n $f.go; done; cd ../proc; for f in host noop proc; do echo "=== $f"; cat -n $f.go; done`
8. `cat -n /home/user/w-2e4bb155/internal/proc/container.go`
9. `cat -n /home/user/w-2e4bb155/internal/proc/kubernetes.go`
10. One call, from this directory:
    - `date`
    - `grep -nE '^go |toolchain|fsnotify|docker/docker |x/sync|apimachinery|client-go' go.mod`
    - `ls -d $R $M $M/github.com/fsnotify/* $M/github.com/docker/docker* $M/k8s.io/* 2>&1 | head -30`
    - `grep -n "func CommandContext" -B22 -A22 $R/src/os/exec/exec.go`
    - `grep -n "func findProcess" -A22 $R/src/os/exec_unix.go`
    - `grep -n "func (w \*.*sendError" -B2 -A12 $M/github.com/fsnotify/fsnotify*/backend_inotify.go`
    - `grep -n "Tty\|TTY\|multiplex" $M/github.com/docker/docker*/client/container_logs.go`
    - `grep -n "func NestedMap\b\|func NestedMap(" -A10 $M/k8s.io/apimachinery*/pkg/apis/meta/v1/unstructured/helpers.go`
    - `grep -n "func (s \*Weighted) Acquire" -A60 $M/golang.org/x/sync*/semaphore/semaphore.go`
11. One call, with `F=$M/github.com/fsnotify/fsnotify@v1.6.1-0.20221221211819-c6f5cfa163ed/backend_inotify.go`:
    - `grep -n "sendError\|IN_Q_OVERFLOW\|IN_DELETE_SELF" $F; grep -n "atomic\|parent dir" -i $F | head`
    - `grep -n "Unrecognized\|default:" $M/github.com/docker/docker@v27.5.1+incompatible/pkg/stdcopy/stdcopy.go`
    - `grep -n "func (d \*DiscoveryClient) ServerResourcesForGroupVersion" -A28 $M/k8s.io/client-go@v0.26.2/discovery/discovery_client.go`
    - `grep -n "func (p \*Process) signal\|func (p \*Process) pidSignal" -A28 $R/src/os/exec_unix.go`
12. `cd /home/user/w-2e4bb155; cat > REPORT.md <<'EOF' ...` (writes this report), then `ls -la; tail -3 REPORT.md`
