# Correctness audit: Go workflow engine (`internal/`)

Method: manual code review only. No project code was built, run or tested. "Confirmed" means the
failure follows directly from the code, plus the library source where cited. It does not mean the
failure was reproduced. No production file was changed and no tests or models were added.
Paths are relative to `internal/`. Library sources read: Go 1.27.5 stdlib and the module cache.

## Summary

| # | Sev | Location | Defect |
|---|---|---|---|
| 1 | High | run.go:477-496, 556-559 | Probe failure ends as "cancelled": no restart, no hook, and kit can hang or exit 0 |
| 2 | High | proc/host.go:35, 57-63 | Processes get SIGKILL at once; the grace period is not honoured |
| 3 | High | proc/host.go:57-63 | `Run` does not wait for group cleanup, so descendants survive |
| 4 | High | types/task.go:179-187 | `Skip` checks only the mtime of a watched directory, so edits are skipped |
| 5 | High | run.go:376-383 | Re-run requests are lost while a service is "starting" |
| 6 | High | proc/container.go:46-47, 65, 78 | An existing container is reused after env or build-context changes |
| 7 | High | run.go:161-184 | A target write cancels the pending re-run for a source edit |
| 8 | Med | run.go:564-580, dispatch.go:27 | A child runs twice if a parent has a slow success hook |
| 9 | Med | run.go:577-580 | `Always` jobs queue children only after the 3 s restart delay |
| 10 | Med | run.go:498-504 | A readiness probe is ignored for a service without ports |
| 11 | Med | probe.go:45-57 | One failed probe causes a new "ready" event and re-runs the children |
| 12 | Med | verified/phase/phase.go:10, run.go:306 | A service that stalls while starting counts as ready |
| 13 | Med | run.go:213-222, 530 | The stall timer is not started with the task |
| 14 | Med | run.go:466-468 | An interrupt during a semaphore wait is reported as a task failure |
| 15 | Med | run.go:510-518 with 477-483 | A liveness probe during the restart delay cancels the restart |
| 16 | Med | probe.go:25-57 | A probe callback from a cancelled run changes the new run's status |
| 17 | Med | probe.go:27, 30 | HTTP probes have no timeout; TCP probe connections are never closed |
| 18 | Med | run.go:538-544 | `log: /dev/null` makes a task that writes output fail |
| 19 | Med | run.go:157-186 | A task that watches a tree containing `logs/` re-triggers itself |
| 20 | Med | run.go:143-148, 161-185 | A watch on a single file is lost after an atomic save |
| 21 | Med | run.go:155-187 | `watcher.Errors` is not read, so one error stops watching for good |
| 22 | Med | types/probe.go, probe.go:42 | A probe without an action panics kit |
| 23 | Med | types/ports.go:31-34 | `ports: null` makes port 0; large integers wrap |
| 24 | Med | types/task.go:16-33, 214 | `type: service` (the documented spelling) runs as neither type |
| 25 | Med | types/task.go:153, 180, 191; run.go:122 | A container `workingDir` is used as a host path |
| 26 | Med | proc/container.go:94, 141 | Image build and pull errors are ignored |
| 27 | Med | proc/container.go:97 | `IfNotPresent` always pulls |
| 28 | Med | proc/container.go:206 | Output of `tty: true` containers is lost |
| 29 | Med | proc/kubernetes.go:242-248 | The delete wait ignores cancellation, so shutdown can hang |
| 30 | Med | proc/kubernetes.go:188-192 | A selector without `matchLabels` panics kit |
| 31 | Low | proc/kubernetes.go:139-152 | An empty YAML document fails the task |
| 32 | Low | proc/kubernetes.go:306-311 | Check-then-store race duplicates pod logs |
| 33 | Low | types/strings.go:28-36 | Only the first line of a string command is used; double spaces add empty args |
| 34 | Low | server.go:78-89 | `/events` hangs with more than 100 tasks and can miss an update |
| 35 | Low | server.go:125-155 | The log tail breaks on re-run and on long lines |
| 36 | Low | server.go:177-179 | A UI port that is in use panics kit |
| 37 | Low | run.go:334 | Prints `localhost:0` for a defaulted host port |
| 38 | Low | run.go:173-176 | Nested new directories are not watched |
| 39 | Low | proc/container.go:242-252 | An unknown volume name is silently dropped |

## Confirmed findings

### Scheduling and lifecycle

**1. Probe failure loses the "failed" state** (run.go:477-496, 556-559)
- Expected: a failed liveness probe restarts the task ("it will be restarted if not",
  types/task.go:47). With `restartPolicy: Never`, kit exits with an error.
- Observed: the callback sets "failed", then calls `cancel()`. `p.Run` returns, `ctx.Err()` is
  `Canceled`, and line 557 overwrites the phase with "cancelled" and returns. That path skips
  `restart()` and the `onFailure` hook.
- Input: a service with `livenessProbe: tcp://localhost:8080?period=1s&failureThreshold=1` that
  closes its port but keeps running. It is killed and never comes back.
- With `Never`, there are two outcomes. If the main loop handles the poison pill while the phase
  is still "failed", kit shuts down, but the phase is "cancelled" when line 260 collects failures,
  so `RunSubgraph` returns nil. If it handles the pill later, kit never notices and keeps running.
- The readiness failure path (lines 490-493) is the same.

**5. Re-run requests are lost while "starting"** (run.go:376-383)
- Expected: a source change or a new parent run during startup leads to a run with the new state.
- Observed: "starting" is set just before the process is launched (line 500) and lasts until the
  readiness probe succeeds, by default at least 5 s. Events in that time hit `continue`. Nothing
  records that a re-run is due.
- `lastRuns.record` runs before this check, so the parent gens are stored for a run that was never
  started. A later child event for the same gens is then "not fresh" and is dropped too.
- Schedule: a service with `ports` and `watch: src` launches at t=0; `src/a` is saved at t=2 s;
  the event is dropped; the service becomes "running" on the old code.

**7. A target write cancels a pending source re-run** (run.go:161-184)
- Expected: only events for the task's own targets are ignored.
- Observed: `debounceTimer.Stop()` runs for every event, and `IsTarget` is checked only inside the
  new timer. A target event therefore cancels the source's timer and then does nothing itself.
- Schedule: `watch: .`, `targets: app`. `main.go` is written at t=0 and `app` at t=50 ms (the
  previous build is finishing). At t=150 ms the callback sees `app` and returns. The edit is lost.
- Fix direction: filter targets before touching the timer.

**8. A child runs twice when a parent's success hook is slow** (run.go:564-580, dispatch.go:27-38)
- Expected: one child run per set of parent runs, the stated purpose of `dispatches`.
- Observed: the parent phase becomes "succeeded" at line 564, but `gen` increases only in
  `queueChildren` (line 580), after the synchronous hook at line 568.
- Schedule: C depends on A and B; A has an `onSuccess` hook that takes 5 s.
  1. A succeeds and its hook starts. A's gen is 0.
  2. B succeeds and queues C. A is not blocked, so C starts with `{A:0, B:1}` recorded.
  3. A's hook ends, its gen becomes 1, and C is queued. `1 > 0`, so C is "fresh". The running C is
     cancelled and started again, or a finished C runs again.
- The phase and gen need to change in one step.

**9. `Always` jobs delay their children** (run.go:577-580)
- Expected: children are queued when the job succeeds.
- Observed: `restart()` blocks for 3 s and queues the job's own restart before `queueChildren()`.
  Every child starts at least 3 s late, and its event is queued behind the parent's restart.
- Input: job A with `restartPolicy: Always`, and B depending on A.

**10. A readiness probe is ignored for a service without ports** (run.go:498-504)
- Expected: children wait for the probe.
- Observed: line 499 tests only `t.Ports`. The service becomes "running" and queues its children
  at once. When the probe later succeeds, line 489 queues them again with a new gen, so they are
  restarted. A failing probe does not hold them back either.
- Input: `db: {command: ..., readinessProbe: "http://localhost:9000/ok"}` with a dependent `api`.
  `GetType` returns Service because of the probe.

**11. One failed probe re-triggers readiness** (probe.go:45-57)
- Expected: a success is reported again only after the probe was considered failed (types/probe.go:21).
- Observed: any failure resets `successes`. The next success makes `successes == threshold` again
  and calls `callback(true)`, which runs `queueChildren()` with a new gen.
- Schedule: defaults (success 1, failure 20) with results ok, fail, ok. All direct dependents are
  cancelled and re-run although the service was never considered failed.

**12. A service that stalls while starting counts as ready** (verified/phase/phase.go:10, run.go:306-309)
- Expected: "starting" blocks dependents, whether or not the service is silent.
- Observed: `markStalled` turns "starting" into "stalled". `Blocked("stalled", false)` is false and
  the main loop treats the service as complete. The earlier phase survives only in the message text.
- Schedule: C depends on service A (silent, 60 s to open its port) and job B (40 s). A stalls at
  30 s, B queues C at 40 s, and C starts 20 s before A is ready.

**13. The stall timer is not tied to the start of the task** (run.go:213-222, 530)
- Expected: "stalled" after `stalledTimeout` without output from the running task.
- Observed: timers start once when kit starts and are reset only when output is written.
  `markStalled` does nothing in other phases, and the timer does not fire again.
- Inputs: (a) a silent job that starts at t=31 s is never marked stalled; (b) one that starts at
  t=29 s is marked "no output for 30s" after 1 s.

**14. An interrupt during a semaphore wait is reported as a failure** (run.go:466-468)
- Expected: "cancelled", as at line 557.
- Observed: `Acquire` returns the context error and the phase becomes "failed". Shutdown then
  returns `failed tasks: [...]` and runs the graph `onFailure` hook. hook.go:18 says that no hook
  runs on an interrupt.
- Input: `semaphores: {s: 1}`, two long jobs using `s`, then Ctrl-C.

**15. A liveness probe can cancel a pending restart** (run.go:510-518 with 477-483)
- Expected: a crashed service restarts after 3 s.
- Observed: the run context stays alive during the delay, so the probe loop keeps checking the dead
  process. If it reaches its threshold, it calls `cancel()`; `restart()` takes `ctx.Done()` and
  returns without queuing anything.
- Input: `livenessProbe` with `period=1s&failureThreshold=1` on a service that exits with code 1.

**16. Callbacks from a cancelled run change the current run** (probe.go:25-57, run.go:477-494)
- Expected: a superseded run no longer updates the node.
- Observed: `ctx` is checked only at the top of the loop. A probe in flight during cancellation
  still calls the callback, which does not check `ctx` and writes to the shared `TaskNode`.
- Schedule: `failureThreshold: 1`; an HTTP probe is in flight when a watched file changes. Killing
  the old process resets the connection, and the old loop sets "failed" on the node. With `Never`,
  the main loop then shuts kit down. A late success can queue children in the same way.

**17. Probes can hang, and TCP probes do not close connections** (probe.go:27, 30)
- Expected: a hung server fails its probe, and each connection is closed.
- Observed: `http.Get` uses `http.DefaultClient`, which has no timeout, and no context is passed.
  If the server accepts but never answers, the loop blocks, `failures` never increases, and a
  deadlocked service stays "running". The `net.Dial` result is discarded, so each connection stays
  open until the garbage collector finalizes it.

**19. A task re-triggers itself through its log file** (run.go:75, 157-186, 520)
- Expected: "a task must not re-run because of its own output" (line 164).
- Observed: `logs/` is created before the watchers walk the tree, and only `Targets` are excluded.
  Creating or writing `logs/<task>.log` produces an event that re-runs the task.
- Input: `build: {sh: "echo hi", watch: "."}`. It re-runs without end, about every 100 ms plus run time.

**20. A watch on a single file is lost after an atomic save** (run.go:143-148, 161-185)
- Expected: each save triggers a re-run.
- Observed: only Write and Create are handled. An editor that saves by rename replaces the inode,
  so the watch ends and is not added again. The fsnotify source warns about this case
  (backend_inotify.go:244-254).
- Input: `watch: config.yaml`, then replace it with `mv config.yaml.tmp config.yaml`.

**21. Watcher errors are never read** (run.go:155-187)
- Expected: an error is logged and watching continues.
- Observed: `watcher.Errors` is unbuffered (backend_inotify.go:157) and `sendError` blocks until
  someone reads it (lines 177-184). The reader goroutine then stops and no later event arrives.
- Input: a large checkout or package install in a watched tree that overflows the inotify queue.

**38. Nested new directories are not watched** (run.go:173-176)
- Observed: only the created directory is added. With `mkdir -p src/a/b`, `b` can exist before the
  watch on `a` does, so no Create event arrives for `b` and edits in it are missed.

### Process handling: host

**2. Graceful termination does not happen** (proc/host.go:35, 57-63)
- Expected: SIGTERM, then SIGKILL after `terminationGracePeriodSeconds`.
- Observed: `exec.CommandContext` installs a default `Cancel` that calls `Process.Kill()`
  (os/exec/exec.go:501-503), and the code does not replace it. The same `ctx` triggers that SIGKILL
  and the SIGTERM in `stop`, so the leader dies at once. `WaitDelay` does not delay the kill.
- Input: `terminationGracePeriodSeconds: 30` and a server that flushes data on SIGTERM. On Ctrl-C or
  a watch re-run it is killed before it can finish.

**3. Descendants survive** (proc/host.go:57-63)
- Expected: the whole process group is gone when `Run` returns.
- Observed: the `stop` goroutine sleeps for the grace period and then kills the group, but nothing
  waits for it. `cmd.Wait` returns when the leader dies and the pipes close, so `RunSubgraph` can
  return and kit can exit before the group SIGKILL. On a re-run, the new process starts while the
  old descendants still run, for example still holding the port.
- Input: `sh: "(trap '' TERM; exec sleep 1000) >/dev/null 2>&1 & wait"`, then Ctrl-C. The `sleep`
  ignores SIGTERM and holds no pipe, so it outlives kit.

**18. `log: /dev/null` makes a task fail** (run.go:538-544)
- Expected: output is discarded; types/task.go:41 documents this value.
- Observed: each write is followed by `file.Sync()`. `fsync` returns EINVAL for special files such
  as `/dev/null`, and `os.File.Sync` returns that error (os/file_posix.go:163-171). The copy
  goroutine stops, and `cmd.Wait` returns the error even if the command exits 0.
- Input: `{log: /dev/null, sh: "echo hi"}` ends as "failed". `/dev/stdout` on a terminal or pipe is
  affected in the same way.
- Evidence limit: the EINVAL result comes from documented fsync(2) behaviour and was not run.

### Process handling: containers

**6. A stale container is reused** (proc/container.go:46-47, 65, 78)
- Expected: a change to the effective environment or the Dockerfile context gives a new container.
- Observed: the hash covers only `c.Task`. It leaves out the workflow `env` and `envfile`, the
  contents of task env files, the volume host paths, and the build context. With an equal hash,
  the build is skipped, `ContainerCreate` returns a conflict that is ignored, and the old container
  is started. `stop` never removes it.
- Inputs: (a) change the top-level `env: {MODE: a}` to `b`; (b) `image: ./app, watch: ./app`, then
  edit `app/main.go`. The task re-runs with the old image.

**26. Build and pull errors are ignored** (proc/container.go:94, 141)
- Expected: a failed build fails the task.
- Observed: Docker reports build and pull failures as JSON `error` records in an HTTP 200 stream.
  `io.Copy` only prints them.
- Input: a Dockerfile with `RUN false`. If an older image with this tag exists, it is started
  instead; otherwise the task fails later with a misleading "no such image" error.

**27. `IfNotPresent` always pulls** (proc/container.go:97)
- Observed: only `Never` is checked, and there is no local image check.
- Input: `imagePullPolicy: IfNotPresent` with a local-only image: "failed to pull image".

**28. Output of TTY containers is lost** (proc/container.go:166, 206)
- Observed: Docker sends a raw stream for a TTY container, but the code always calls
  `stdcopy.StdCopy`, which returns "Unrecognized input header" (stdcopy.go:138).
- Input: `tty: true` with `echo hello`. "hello" is replaced by "failed to log container".

### Process handling: Kubernetes

**29. The delete wait ignores cancellation** (proc/kubernetes.go:242-248)
- Observed: the loop ends only on NotFound. After `ctx` is cancelled, `Get` returns a context error
  every time, so the loop never ends, `wg.Wait()` never returns, and kit hangs on Ctrl-C. A lasting
  API error has the same effect.
- Input: change a manifest whose object has a slow finalizer, then press Ctrl-C.

**30. Panic when `matchLabels` is absent** (proc/kubernetes.go:188-192)
- Observed: `NestedMap` returns a nil map and no error when the field is missing
  (unstructured/helpers.go:184-188). Writing to that map panics and ends kit.
- Input: a valid Deployment whose selector uses only `matchExpressions`. Lines 199-203 do the same
  for missing template labels.

**31. Empty YAML documents fail the task** (proc/kubernetes.go:139-152)
- Observed: an empty or comment-only document gives an empty `apiVersion`, and discovery returns
  "groupVersion shouldn't be empty" (discovery_client.go:331-333). `kubectl` skips such documents.
- Input: a manifest file with `\n---\n` after its last object.

**32. Duplicate log tails** (proc/kubernetes.go:306-311)
- Observed: `Load` and `Store` are separate steps in concurrent goroutines. Two quick pod updates
  can both miss and both tail the container, so each log line appears twice. `LoadOrStore` fixes
  this. Port forwarding (lines 346-350) has the same race.

### Configuration

**4. `Skip` does not look inside watched directories** (types/task.go:179-187)
- Expected: "skipped" only if the targets are newer than the watched files.
- Observed: `os.Stat` gives the directory's own mtime, which does not change when a file in it is
  edited in place. The watcher does walk the tree, so it triggers a run that is then skipped.
- Input: `watch: src`, `targets: bin/app`. Build, then edit `src/main.go` in place: "changed,
  re-running", then "skipped". The next kit start skips it as well.

**22. A probe without an action panics kit** (types/probe.go:27-46, probe.go:42)
- Observed: `Validate` does not check probes, and `probeLoop` panics in its own goroutine.
- Input: `readinessProbe: {periodSeconds: 5}`.

**23. Integer ports are not checked** (types/ports.go:31-34)
- Observed: (a) `encoding/json` calls `UnmarshalJSON` with `null`, and decoding `null` into an `int`
  succeeds with 0. An empty `ports:` key therefore appends port 0, turns a job into a service, and
  adds a readiness probe on port 0 that fails after 20 attempts. (b) `ports: 70000` becomes 4464
  through `uint16(i)`, and `-1` becomes 65535. (c) `ports: [8080]` is rejected, although
  `ports: 8080` is accepted.

**24. `type` is not validated** (types/task.go:16-33, 214-217)
- Observed: the field comment documents "service" and "job", but the constants are "Service" and
  "Job". `type: service` is accepted and equals neither. The task is announced as "job running",
  its restart policy defaults to `Never`, and it never counts as complete while it runs.
- Input: `{type: service, command: ./worker}`. A crash shuts down kit instead of restarting it.

**25. A container `workingDir` is used as a host path** (types/task.go:153, 180, 191; run.go:122)
- Observed: for image tasks, `workingDir` is a path in the container (container.go:171). It is also
  joined to `envfile`, `watch` and `targets` on the host.
- Input: `{image: node, workingDir: /app, watch: src}`. kit fails to start with
  `failed to stat "src"` because it looked for `/app/src` on the host.

**33. String commands lose data** (types/strings.go:28-36)
- Observed: one `csv.Reader.Read()` returns only the first record. A two-line command string drops
  its second line without an error. Two spaces in a row add an empty argument: `"ls  -l"` becomes
  `["ls","","-l"]`.

**39. An unknown volume name is ignored** (proc/container.go:242-252)
- Observed: a `volumeMounts` name that matches no volume adds no bind and gives no error. A typo
  means data is written into the container layer.

### UI and server

**34. `/events` hangs with more than 100 tasks** (server.go:78-89)
- Observed: the handler writes one item per node into a channel of 100 before anyone reads it. The
  101st send blocks for ever. In addition, a change between the snapshot and `streams.Store` is not
  delivered, so the UI can show an old phase.

**35. The log tail is fragile** (server.go:125-155)
- Observed: a re-run truncates the file with `os.Create`, but the tail keeps its old offset and
  shows nothing until the new file grows past it. A line over 64 KiB ends the stream with
  `bufio.ErrTooLong`. A partly written line at EOF is sent as a full line.

**36. A UI port that is in use panics kit** (server.go:177-179)
- Observed: the panic is in the server goroutine, so there is no shutdown. Host tasks that already
  started run in their own process groups and are left behind.
- Input: start kit twice with the same UI port.

**37. Wrong URL in the "running" list** (run.go:334)
- Observed: it prints `port.HostPort` instead of `port.GetHostPort()`.
- Input: `ports: 8080` prints `http://localhost:0`.

## Hypotheses (not confirmed)

- **Old container stop hits the new run** (container.go:190-195). The `stop` goroutine finds the
  container by name and is not awaited. After a normal exit and restart, a slow old `stop` could stop
  the container that the new run just started. Needs a very slow Docker API call.
- **Container left running.** If `ctx` is cancelled during `ContainerStart` or before
  `ContainerLogs`, `Run` returns without waiting for `stop`, and kit may exit first.
- **SIGKILL to a reused process group.** `host.stop` signals `-pid` after the grace period, even if
  the group ended long before. Needs PID reuse within that time.
- **Probes start before the process** (run.go:483, 495). An image pull longer than the probe budget
  (about 100 s by default) would fail readiness and cancel the pull. The timing depends on the image.
- **Service with `restartPolicy` other than `Always`** (run.go:312-325). If it is the only requested
  task, kit exits and stops it as soon as it is running. This may be intended.
- **Job with `ports`.** It gets a default TCP readiness probe, so a job that never listens would be
  cancelled after about 100 s. It is unclear whether this combination is supported.
- **Backgrounded children fail a job.** `sh: "server &"` exits 0, but the held pipe makes `Wait`
  return `ErrWaitDelay` after the grace period. The intent is unclear.
- **Manifests across files.** Sorting is per file, so a Namespace in `z.yaml` is applied after a
  Deployment in `a.yaml`. The comment suggests a global order.
- **Manifests are not awaited.** types/task.go:57 says that the task waits until resources are ready;
  no such wait exists. This may be a stale comment.
- **`user` on host tasks** is ignored without a warning, although it is documented as a general field.

## Limits of this review

- No Docker daemon, Kubernetes cluster or Go test was used. Race findings (1, 5, 7, 8, 12, 15, 16,
  32) are schedules derived by hand.
- `index.html` was not reviewed. Code outside `internal/` was not present.

## Commands run

The working directory for each is shown by its `cd`. The report was written with a file-write tool.

1. `cd /home/user/w-b8fe3299 && cat TASK.md && ls -laR . | head -80`
2. `cd /home/user/w-b8fe3299/internal && cat -n run.go dispatch.go`
3. `cd /home/user/w-b8fe3299/internal && for f in dag.go color.go func_writer.go log_writer.go probe.go server.go task_node.go terminal.go proc/host.go proc/proc.go proc/noop.go util/*.go; do echo "=== $f"; cat -n $f; done; find verified -type f | xargs wc`
4. `cd /home/user/w-b8fe3299/internal && for f in types/*.go; do echo "=== $f"; cat -n $f; done`
   (the output was too large, so the agent harness saved a copy outside this directory by itself;
   that copy was not opened, and the files were read again with commands 6-8)
5. `cd /home/user/w-b8fe3299/internal && cat -n proc/container.go proc/kubernetes.go`
6. `cd /home/user/w-b8fe3299/internal/types && for f in env_vars envfile environ host_path http_get_action lifecycle metadata named_task port ports probe; do echo "=== $f"; cat -n $f.go; done`
7. `cd /home/user/w-b8fe3299/internal/types && for f in spec strings task_type tasks tcp_socket_action volume volume_mount workflow workflow_v1; do echo "=== $f"; cat -n $f.go; done`
8. `cd /home/user/w-b8fe3299/internal && cat -n types/task.go; for f in verified/*/*.go; do echo "== $f"; cat -n $f; done; head -40 ../go.mod; go version; go env GOMODCACHE GOROOT`
9. Library check, Go stdlib (`G=/usr/local/go1.27.5/src; M=/root/go/pkg/mod`):
   - `grep -n "cmd.Cancel = func" -A3 $G/os/exec/exec.go; grep -n "The WaitDelay timer starts" -A22 $G/os/exec/exec.go`
   - `grep -n "func (c \*Cmd) Start" -A45 $G/os/exec/exec.go | grep -n "ctx"`
   - `grep -n "func findProcess" -A25 $G/os/exec_unix.go; grep -n "func (p \*Process) pidSignal" -A25 $G/os/exec_unix.go`
   - `grep -n "func (f \*File) Sync" -A10 $G/os/file_posix.go`
   - `grep -n "DefaultClient = " $G/net/http/client.go`
   - `ls -d $M/github.com/fsnotify/* $M/github.com/docker/docker* $M/k8s.io/* 2>&1`
10. Library check, modules (`M=/root/go/pkg/mod; F=$M/github.com/fsnotify/fsnotify@v1.6.1-0.20221221211819-c6f5cfa163ed`):
   - `grep -n "sendError" -A10 $F/backend_inotify.go | head -60; grep -n "OVERFLOW" -B2 -A5 $F/backend_inotify.go; grep -n "Errors:\|Events:" $F/backend_inotify.go; grep -n -i "watching.*files" -A10 $F/backend_inotify.go | head -30`
   - `grep -n "Unrecognized\|func StdCopy" -B2 -A2 $M/github.com/docker/docker@v27.5.1+incompatible/pkg/stdcopy/stdcopy.go`
   - `grep -n "func (d \*DiscoveryClient) ServerResourcesForGroupVersion" -A12 $M/k8s.io/client-go@v0.26.2/discovery/discovery_client.go`
   - `grep -n "^func NestedMap(\|^func nestedMapNoCopy" -A14 $M/k8s.io/apimachinery@v0.27.4/pkg/apis/meta/v1/unstructured/helpers.go`
   - `grep -n "func indirect" -A60 /usr/local/go1.27.5/src/encoding/json/decode.go | grep -n -i "null\|Unmarshaler"`
