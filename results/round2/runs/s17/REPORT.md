# Audit: scheduler and port parsing

Method: manual code review only. Nothing was built, run or tested, so "confirmed" means the
behaviour follows directly from the code (and, where cited, from library source read in the module
cache). It does not mean it was reproduced. No tests or models were added; no production file was
changed. Paths are relative to this directory.

## Requirement summary

| Requirement | Result | Findings |
|---|---|---|
| Newer run abandons all earlier active/queued runs | Violated | 1, 9 |
| Every shared slot is given back however a run ends | Violated | 2 |
| Any dependency cycle is refused before anything runs | Violated | 3 |
| Default readiness uses the host-reachable port | Violated | 4 |
| Unready service not ready merely due to output after quiet | Violated | 5 (related: 6, 7) |

## A. Confirmed findings: the five requirements

### 1. Queued runs cannot be cancelled, so superseded runs still execute
- Where: `internal/run.go:368` (`node.doCancel()`), `377-381` (`setCancel` only after `node.mu.Lock()`).
- Expected: requesting a run abandons every earlier active or queued run; only the newest executes.
- Observed: a run registers its cancel function only after it gets the node lock. A queued run is
  therefore invisible to `doCancel`, which only reaches the last run that got the lock.
- Schedule: watched task `t`, run A active and slow to stop (e.g. handles SIGTERM in child processes).
  1. Change 1: main loop cancels A, starts goroutine B; B blocks on `node.mu`.
  2. Change 2, before A exits: `doCancel` cancels A again, not B; goroutine C blocks too.
  3. A exits, B gets the lock with a live context and passes the check at 389. B executes in full.
     If `t` is a service, B never ends by itself and C, the newest run, never starts.
  If C happens to get the lock first, B executes *after* the newest run.
- Smaller variant: two requests handled before the first goroutine reaches line 381. The second
  `doCancel` calls the initial no-op (line 82) or a finished run's cancel; both runs execute.
- Evidence: the context is created at 379, inside the goroutine and after the lock; nothing else
  (such as a run number) tells B that it is stale. Fix direction: create the context and register
  its cancel in the main loop, before `go`.

### 2. Semaphore slot leaks when a run is cancelled or its log file cannot be created
- Where: `internal/run.go:446` (acquire), `540-542` (only release), early returns at `499-503` and `535-538`.
- Expected: the slot is released however the run ends.
- Observed: the release is a plain statement after both early returns, not a `defer`.
- Input (cancel): `semaphores: {db: 1}`; service `s` with `semaphore: db` and `watch: [src]`. Start
  `s`, then write a file in `src`. The run is cancelled and returns at 537 holding the only slot.
  The re-run waits at 446 for ever ("waiting for semaphore"). Probe failures (459, 471) leak alike.
- Input (log file): task with `semaphore: db` and `log: missing-dir/x.log`: `os.Create` fails, 502
  returns, the slot is lost and every other `db` task waits for ever.
- Evidence: `Release` has one call site. Contrast the mutex at 439, which is deferred.

### 3. Cycles not reachable from a root task are not detected
- Where: `internal/dag.go:68-70` (`len(d.Parents[name]) == 0` guard).
- Expected: any cycle returns an error before anything runs.
- Observed: the search starts only at nodes with no parents. A cycle that no root leads into is missed.
- Inputs:
  - `a: {dependencies: [b]}`, `b: {dependencies: [a]}`, run `a`: no root exists, `findCycle` returns
    nil. In `RunSubgraph` no node is parentless, so nothing is queued (92-96) and the main loop waits for ever.
  - `a: {dependencies: [a]}`: same.
  - The first pair plus an independent `c`, run `c`: `c` executes although the workflow has a cycle.
- Evidence: a member of a cycle always has a parent, so is never a start node. A cycle downstream
  of a root (`r -> a <-> b`) is found. Fix direction: drop the parent-count condition.

### 4. Default readiness probe uses the container port, not the host port
- Where: `internal/types/task.go:111` (`Port: t.Ports[0].ContainerPort`).
- Expected: probe the host-reachable port, `GetHostPort()`.
- Observed: probes `localhost:<containerPort>` (`internal/probe.go:27` dials localhost).
- Input: `image: nginx`, `ports: "80:8080"` (format is container:host, `port.go:42-56`). Docker binds
  host 8080 (`proc/container.go:232-235`) but the probe dials 80. After 20 failures the healthy service
  is marked failed and cancelled. If something unrelated listens on host port 80, the service is
  instead declared ready while it may not be.
- Evidence: both the Docker and Kubernetes paths expose `GetHostPort()` on the host.

### 5. Output after a stall promotes an unready service to "running"
- Where: `internal/task_node.go:71` (`HasSuffix`) against the message built at `:59`; caller `internal/run.go:510`.
- Expected: a service that stalled while "starting" returns to "starting".
- Observed: the message is `"starting with no output for 30s or more"`. It *begins* with the phase, so
  `HasSuffix(..., "starting")` is never true and the phase always becomes "running".
- Input: service with `ports: "8080"` that is silent for 30 s, prints one line at 31 s and opens its
  port at 60 s. At 31 s it becomes "running": `blocked()` is false for dependants, and the main loop
  counts it complete (`run.go:294-297`) and can announce "all requested tasks are running".
- Evidence: `markStalled` is the only writer of phase "stalled". Fix direction: `HasPrefix`, or store
  the previous phase.

## B. Confirmed findings: other scheduler and probe defects

### 6. A stalled service counts as ready even if it was only starting
- Where: `internal/verified/phase/phase.go:10-11`, `internal/run.go:294-297` and `:319`, `task_node.go:56-60`.
- Expected: "starting" blocks dependants, and silence does not change that.
- Observed: "starting" becomes "stalled", and "stalled" does not block for services. No output is needed,
  so fixing finding 5 alone does not fix this.
- Schedule: child `c` depends on service `s` (silent, port not open) and job `j` (takes 40 s). At 30 s
  `s` is "stalled". At 40 s `j` succeeds and queues `c`; `s.blocked()` is false, so `c` starts before `s` is ready.
  Also, if the requested `s` has `restartPolicy: Never`, the next poison pill empties `pendingTasks`
  and the workflow exits as complete.

### 7. An explicit readiness probe is bypassed when the service has no `ports`
- Where: `internal/run.go:478-483`.
- Expected: with a `readinessProbe`, the service is "starting" until the probe passes.
- Observed: the branch tests only `t.Ports != nil`. Otherwise it sets "running" and queues the children
  at once, before the process has even been started (533).
- Input: `s: {sh: "sleep 20; serve", readinessProbe: "http://localhost:8080/ready"}`,
  `c: {dependencies: [s]}`. `c` starts immediately. When the probe later passes, `queueChildren` (468)
  bumps the generation again, so `c` is cancelled and run a second time.

### 8. A failed probe disables the task instead of restarting it, and hides the failure
- Where: `internal/run.go:456-461`, `465-473`, `535-538`.
- Expected: per `types/task.go:47`, a task that fails liveness "will be restarted"; the failure is reported.
- Observed: the callback sets "failed" and calls `cancel()`. When the process ends, line 535 sees a
  cancelled context, overwrites the phase with "cancelled" and returns without `restart()`.
- Input: service (default policy `Always`) with a liveness probe that starts failing. It is killed
  after 20 failures and never comes back. The workflow keeps running, and on shutdown the task is not in
  `failures`. With `Never`, whether the workflow exits depends on whether the main loop reads
  "failed" before it is overwritten.

### 9. A run waiting for a named mutex cannot be abandoned
- Where: `internal/run.go:434-440`; no context check between 439 and 533.
- Expected: a superseded run stops waiting and does nothing further.
- Observed: `mu.Lock()` ignores the context, so the stale run keeps `node.mu` until the mutex is free,
  then continues. For a service without ports it then reports "running" and queues its children (481-482)
  although it is cancelled.
- Schedule: tasks `x` (holds mutex `m`) and port-less service `y` (`mutex: m`, watched, with a child).
  While `y` waits, change its file. When `x` ends, the cancelled run of `y` releases the child, and only
  then can the newest run start.

### 10. Cancelling a semaphore wait is recorded as a task failure
- Where: `internal/run.go:446-449`.
- Expected: "cancelled", as at 535-536.
- Observed: `Acquire` returns `ctx.Err()` on cancellation (x/sync v0.22.0 source) and this is stored as "failed".
- Input: two services sharing a one-slot semaphore; press Ctrl-C. The waiting one is "failed", so
  `RunSubgraph` returns `failed tasks: [...]` for a clean shutdown (243-264). Likewise, when a watched
  job (default `Never`) is superseded while waiting, the main loop can see "failed" + "Never" and stop
  the whole workflow (283-285), if it reads the phase before the new run sets "waiting".

### 11. A brief readiness failure re-runs all dependants
- Where: `internal/probe.go:45-54`, `internal/run.go:466-468`.
- Expected: readiness changes only after `failureThreshold` consecutive failures (`types/probe.go:21-24`).
- Observed: one failure resets `successes`. The next success reaches the threshold again and calls
  `callback(true)`, which increments the generation and queues the children, so `fresh` returns true.
- Input: default thresholds (1 success, 20 failures), probe results `ok, fail, ok`. A dependent job
  such as a database migration that already succeeded is executed again.

### 12. A child with two parents can still run twice
- Where: `internal/run.go:552-556` (also 428-429, 467-468, 481-482) with `415-416`; `internal/dispatch.go:16-27`.
- Expected: one run of the child per set of parent completions, the stated purpose of `dispatch.go`.
- Observed: a parent becomes unblocking (`setNodeStatus`) before its generation is incremented (`nextGen`).
- Schedule: child `c` depends on `p1`, `p2`.
  1. `p1` sets "succeeded" and pauses before `nextGen` (gen 0).
  2. `p2` succeeds, gen 1, queues `c`. The main loop sees both unblocked, records `{p1:0, p2:1}`, starts `c`.
  3. `p1` increments to 1 and queues `c`. `1 > 0`, so it is "fresh": `c` is cancelled and started again.
- Evidence: `setNodeStatus` logs and sends on channels between the two steps. With `restartPolicy: Always`
  on `p1` the window is at least 3 s, because `restart()` runs in between (finding 13).

### 13. A successful `restartPolicy: Always` job delays, and can lose, its children's start
- Where: `internal/run.go:553-556`.
- Expected: children are queued when the job succeeds.
- Observed: `restart()` first sleeps 3 s and queues the job's own next run; only then is `queueChildren` called.
- Schedule: `p` (Always) succeeds; after 3 s its re-run is queued, then child `c`. The old run returns
  and the new run sets `p` to "waiting" before the main loop handles `c`'s event. `c` is blocked and the
  event dropped (351-353). This can recur on every cycle. The 3 s delay itself always occurs.

### 14. Late probe results from an old run change the new run's state
- Where: `internal/probe.go:21-57`, `internal/run.go:456-473`.
- Expected: after a run is cancelled its probes have no effect.
- Observed: the context is checked only before the dial/GET, not before the callback, and requests do
  not carry the context.
- Schedule: `httpGet` readiness probe with `failureThreshold: 1`. Run A's GET is in flight when a file
  change cancels A. A dies, run B gets the lock and sets "starting", then A's GET returns an error:
  the shared node becomes "failed" while B is healthy. With `restartPolicy: Never` this stops the
  workflow. A late success likewise marks B "running" and queues its children.

### 15. HTTP probes have no timeout; TCP probes do not close connections
- Where: `internal/probe.go:30` and `:27`.
- Expected: an unresponsive service fails its probe; probes do not hold resources.
- Observed: `http.Get` uses the default client, which has no timeout. A service that accepts the
  connection and never replies blocks the loop, so no failure is ever counted. The `net.Dial` result is
  discarded, leaving each connection open until garbage collection.
- Input: liveness `http://localhost:8080/` on a deadlocked server: never detected.

### 16. Skip check ignores changes inside watched directories
- Where: `internal/types/task.go:177-185`; compare `internal/run.go:124-136`, which walks directories.
- Expected (`task.go:83`): skip only if targets are newer than the watched files.
- Observed: only the directory's own mtime is read, and editing an existing file does not change it.
- Input: `watch: [src]`, `targets: [app]`, `app` built, then edit `src/main.c` in place. The watcher
  fires, but the task is "skipped" and `app` stays stale.

### 17. Cancelling during a Kubernetes delete hangs for ever
- Where: `internal/proc/kubernetes.go:242-248`.
- Expected: `Run` returns when its context is cancelled.
- Observed: the loop exits only on `IsNotFound`. After cancellation `Get` returns a context error every
  time, so it never exits.
- Input: a changed manifest whose old object is held by a finalizer; press Ctrl-C while it is deleting.
  `wg.Wait()` (`run.go:238`) never returns. On a file change instead, `node.mu` is never released, so
  the newest run never starts.

### 18. The grace period does not protect the main host process
- Where: `internal/proc/host.go:35`, `56-61`.
- Expected: SIGTERM, then SIGKILL after `terminationGracePeriodSeconds`.
- Observed: `exec.CommandContext` with the default `Cancel` calls `Process.Kill()` as soon as the context
  is cancelled (confirmed in the Go source), racing with the SIGTERM from `stop`.
- Input: `terminationGracePeriodSeconds: 30` and a server that flushes data on SIGTERM: it is SIGKILLed at once.

## C. Confirmed findings: port and probe parsing

### 19. Integer `ports` outside 0-65535 are silently truncated
- Where: `internal/types/ports.go:31-34`.
- Expected: an error, as for the string form (`ParseUint(..., 16)`).
- Observed: `uint16(i)` wraps. `ports: 70000` becomes 4464 and `ports: -1` becomes 65535, with no error.

### 20. `ports: null` creates a port 0 and turns a job into a service
- Where: `internal/types/ports.go:20-35`.
- Expected: null means no ports.
- Observed: `encoding/json` calls `UnmarshalJSON` with `null` for a non-pointer field; unmarshalling
  `null` into an `int` succeeds and leaves 0, so `Port{ContainerPort: 0}` is appended.
- Input: a YAML task with an empty `ports:` key. `GetType()` returns Service, the default probe dials
  port 0, and the task is failed and cancelled if it is still running after 20 attempts.

### 21. The displayed URL is `http://localhost:0` when the host port is defaulted
- Where: `internal/run.go:321` uses `port.HostPort`, not `GetHostPort()`.
- Input: `ports: 8080` (integer form leaves `HostPort` 0, `ports.go:33`) or `ports: [{containerPort: 8080}]`.
- Expected `http://localhost:8080`; observed `http://localhost:0`.

### 22. Invalid probe ports and sub-second periods are silently replaced
- Where: `internal/types/probe.go:91-94`, `84-87`.
- Expected: an error, or the value given.
- Observed: errors are discarded. `ParseUint` returns the maximum on overflow, so `tcp://localhost:99999`
  probes 65535. `?period=500ms` truncates to 0, which `GetPeriod` treats as unset: 5 s.

### 23. Two host ports for one container port: only the last is bound
- Where: `internal/proc/container.go:233` (assigns, does not append); same in `internal/types/ports.go:62`.
- Input: `ports: "80:8080 80:8081"` with an image. Expected: both bound. Observed: only 8081, with no
  error. (Once finding 4 is fixed, the default probe would dial the unbound 8080.)

## D. Hypotheses (not confirmed)

- H1. `proc/container.go:190-195`, `266`: the old run's stop goroutine is not awaited and looks the
  container up by *name*. If it is slow, it could stop the container the next run has just started.
  Depends on Docker timing.
- H2. `run.go:153-176`: `watcher.Errors` is never read. The channel is unbuffered in the pinned
  fsnotify version, so one error (e.g. queue overflow) probably stops further events for that task.
- H3. `run.go:140-145`, `158-175`: a directly watched file replaced by rename (common editor save)
  probably loses its watch, as Rename/Remove events are ignored.
- H4. `run.go:464`: a task with explicit `type: Job` and `ports` gets the default readiness probe and
  would be cancelled if it never listens. Possibly intended.
- H5. `types/port.go:31-35`: `ports: [8080]` (integer in a list) is rejected although `ports: 8080` is
  accepted. Possibly intended.
- H6. A semaphore declared with 0 seats makes its tasks wait until shutdown (`Acquire` with n > size
  blocks on the context). Validation may be expected.
- H7. `server.go:72-77`: with more than 100 tasks, `/events` fills its 100-slot buffer before anything
  reads it, so the handler should hang. Outside the scheduler/port scope.

## E. Limits

- No execution, race detector or test was used; findings that depend on timing (1, 10, 12, 13, 14)
  are given as schedules permitted by the code, with no estimate of how often they occur.
- `internal/index.html` was not reviewed. The Docker and Kubernetes code was read mainly for
  cancellation, ports and readiness.

## F. Commands run

Shell commands (`I` = `/home/user/w-6e67f8a3/internal`):

1. `cd /home/user/w-6e67f8a3; cat TASK.md; ls -laR . | head -100`
2. `cd I; for f in run.go dag.go task_node.go probe.go dispatch.go func_writer.go log_writer.go util/*.go verified/*/*.go; do echo "=== $f"; cat -n $f; done`
3. `cd I; for f in types/*.go; do echo "=== $f"; cat -n $f; done`
4. `cd I; for f in proc/*.go server.go color.go terminal.go; do echo "=== $f"; cat -n $f; done; cat -n ../go.mod | head -30`
5. `cd I; for f in dag.go task_node.go probe.go dispatch.go func_writer.go log_writer.go util/*.go verified/*/*.go; do echo "=== $f"; cat -n $f; done`
6. `cd I/types; for f in env*.go h*.go m*.go n*.go po*.go pr*.go; do echo "=== $f"; cat -n $f; done`
7. `cd I/types; for f in s*.go t*.go v*.go w*.go; do echo "=== $f"; cat -n $f; done`
8. `cd I; for f in proc/host.go proc/noop.go proc/proc.go server.go color.go terminal.go; do echo "=== $f"; cat -n $f; done; head -30 ../go.mod`
9. `M=$(go env GOMODCACHE); R=$(go env GOROOT)`, then, in the same call: `sed -n 25,110p` of
   `$M/golang.org/x/sync@v0.22.0/semaphore/semaphore.go`; `grep -n "Errors\b"` in the pinned fsnotify
   `backend_inotify.go`; `grep -n "Process.Kill()" -B6 $R/src/os/exec/exec.go | head -60`;
   `grep -n "rangeError" -B2` in `$R/src/strconv/atoi.go` and `$R/src/internal/strconv/atoi.go`;
   `grep -n "decodingNull" $R/src/encoding/json/decode.go`
10. `cat > /home/user/w-6e67f8a3/REPORT.md` (heredoc, writes this file), then
    `ls -la /home/user/w-6e67f8a3` and `tail -5 /home/user/w-6e67f8a3/REPORT.md`

File-viewer reads (not shell): `I/run.go`, `I/proc/container.go`, `I/proc/kubernetes.go`.

Note: the output of commands 2-4 was too long to display, so the tool harness automatically saved
copies under its own directory in `/root/.claude`, outside this directory. Those copies were not
opened; the files were re-read in place with commands 5-8 and the file viewer.
