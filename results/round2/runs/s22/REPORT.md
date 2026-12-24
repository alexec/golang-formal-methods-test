# Audit: scheduler and port parsing

Technique: manual code review only. No project code, test or model was executed, and no files other than
this report were added. "Confirmed" means the behaviour follows directly from the source read (project code, and
where cited the Go standard library / module cache); it does **not** mean it was reproduced at run time.
Paths are relative to `internal/`.

## Confirmed findings: scheduler

### S1. Only the last-listed dependency is checked (High)
- **Where:** `run.go:348-355`. The loop does `blocked = parent.blocked()`, overwriting earlier results.
- **Expected:** a task starts only when every parent is unblocked (comment at `run.go:347`).
- **Observed:** an earlier blocked parent is logged, then forgotten if a later parent is not blocked.
- **Input/schedule:** `c: {dependencies: [a, b]}`; `a: sleep 60`, `b: true`. `b` succeeds and queues `c`.
  Loop: `a` running job -> `blocked=true`; `b` succeeded -> `blocked=false`. `c` starts while `a` runs. When `a`
  succeeds its gen rises, so `c` is cancelled and re-run (or it has already finished against missing inputs).
  If `a` *fails*, `c` has still run.
- **Evidence:** no `break` or `||`; parent order is the `dependencies` order (`run.go:58-62, 87-89`).

### S2. A two-parent child can still run twice: `succeeded` is published before the gen is bumped (High)
- **Where:** `run.go:554-566` with `425-426` (also `438-439`, `478-479`, `492-493`), `361-369`; `dispatch.go:16-27`.
- **Expected:** one child run per set of parent runs (`dispatch.go:12-15`).
- **Observed:** the phase becomes `succeeded` first; `nextGen()` runs only after the `onSuccess` hook (and after the
  3 s restart delay). In that window the parent is unblocked but has its old gen.
- **Schedule:** `c` depends on jobs `a`, `b`; `b` has an `onSuccess` hook taking 5 s. (1) `b` sets `succeeded`, hook
  starts. (2) `a` succeeds, gen(a)=1, queues `c`. (3) Main loop: neither blocks; records `{a:1,b:0}`; starts `c`.
  (4) Hook ends, gen(b)=1, queues `c`. (5) `fresh` sees 1 > 0, so `c` is cancelled and run again.
- **Evidence:** the phase and the gen are separate critical sections in `task_node.go:43-48, 82-86`. Without a hook
  the window is small but still present.

### S3. A service that never became ready is treated as up once it is "stalled" (High)
- **Where:** `task_node.go:53-63`, `verified/phase/phase.go:9-11`, `run.go:299-302`.
- **Expected:** a `starting` service blocks its children and is not complete.
- **Observed:** `markStalled` turns `starting` into `stalled`; `Blocked("stalled", false)` is false and the
  completion check accepts `stalled` for services. The original phase survives only in the message text.
- **Schedule:** service `s` has `ports: 8080`, prints nothing and is not listening after 30 s (probe allows about
  100 s). It becomes `stalled`. Any later child event (a watched file of the child, or another parent finishing) starts
  the child. Any later poison pill can log "all requested tasks are running"; with `restartPolicy: Never` kit
  exits as "completed".

### S4. Service with a readiness probe but no `ports` releases its children immediately (High)
- **Where:** `run.go:488-494`.
- **Expected:** children wait for the readiness probe.
- **Observed:** the test is `t.Ports != nil`, not "has a readiness probe". The task is set to `running` ("no ports to
  expose") and `queueChildren()` is called at once. When the probe later succeeds, `queueChildren()` runs again
  (`run.go:477-479`), the gen rises, and the children are cancelled and restarted.
- **Input:** `s: {sh: ./server, readinessProbe: "http://localhost:8080/ready"}`, `c: {dependencies: [s]}`.
  `GetType()` returns Service because of the probe (`types/task.go:208`).

### S5. Probe failure is overwritten by `cancelled`: no restart, no hook, exit status lost (High)
- **Where:** `run.go:467-471, 480-483, 544-549`.
- **Expected:** a task that fails liveness is restarted (`types/task.go:47`, `types/probe.go:11`); with policy
  `Never` the failure is reported.
- **Observed:** the callback sets `failed`, then calls `cancel()`. `p.Run` returns, `ctx.Err()` is `Canceled`, so the
  phase becomes `cancelled` and the goroutine returns before the hook and restart code.
- **Input:** a service with default policy `Always` and a failing `livenessProbe`: it is stopped, never restarted, and
  kit idles. With `Never`: if the main loop sees `failed` it cancels, but the shutdown summary then
  reads `cancelled`, finds no failures and returns `nil`; if it sees `cancelled` first, kit does not exit.

### S6. `failures` is cumulative, not consecutive (High)
- **Where:** `probe.go:45-50`. Success does not reset `failures`.
- **Expected:** "minimum consecutive failures" (`types/probe.go:23`).
- **Input:** `failureThreshold: 3`, results F S S F S S F: the third isolated failure calls `callback(false)` and
  the service is stopped. With defaults, 20 isolated failures over any uptime do it.

### S7. One transient readiness failure re-runs all children (Medium)
- **Where:** `probe.go:46-53`, `run.go:476-479`.
- **Expected:** below `failureThreshold` the service is still ready, so recovery is not a new readiness event.
- **Observed:** one failure resets `successes` to 0; the next success equals the threshold again, calls
  `callback(true)`, bumps the gen and queues every child, which cancels running children and re-runs finished ones.
- **Schedule:** default thresholds, probe results S F S.

### S8. Cancelling a task that waits for a semaphore marks it `failed` (High)
- **Where:** `run.go:456-459`.
- **Expected:** cancellation gives `cancelled`, as at `run.go:545-549`.
- **Observed:** `Acquire` returns `ctx.Err()`, and the phase is unconditionally `failed`.
- **Schedule A (shutdown):** `semaphores: {x: 1}`; long jobs `a`, `b` both use `x`; press Ctrl-C. `b` becomes `failed`,
  so kit returns "failed tasks: [b]" and runs the graph `onFailure` hook although nothing failed.
- **Schedule B (watch):** `b` is waiting and its watched file changes. The old run sets `failed` and sends a pill; if the
  main loop handles it before the new run sets `waiting`, the default job policy `Never` shuts down all of kit.

### S9. Run continues after cancellation while waiting for a mutex (Medium)
- **Where:** `run.go:444-450`; the only early `ctx.Err()` check is at 399.
- **Expected:** a run cancelled while waiting stops when it gets the lock.
- **Observed:** `mu.Lock()` ignores ctx and nothing checks ctx afterwards. A port-less service then sets `running` and
  calls `queueChildren()`; the process is never started, because `exec.Cmd.Start` rejects a done context.
- **Schedule:** `m` holds mutex `k`; service `s: {type: Service, mutex: k, sh: ...}` with child `c` waits. A watched file
  of `s` changes, cancelling run 1. `m` finishes; run 1 gets the lock, publishes `running`, bumps the gen and queues
  `c`, which can start with no `s` process. Run 2 of `s` queues `c` again.

### S10. `restartPolicy: OnFailure` is documented but not implemented (Medium)
- **Where:** `types/task.go:85`; `run.go:288, 307, 560` (the only policy comparisons).
- **Expected:** a failed task restarts.
- **Observed:** it is not `Always`, so there is no restart; it is not `Never`, so failure does not end kit. The task stays
  `failed` and kit waits until interrupted.
- **Input:** `t: {sh: "exit 1", restartPolicy: OnFailure}`.

### S11. `restartPolicy: Always` jobs queue their own restart before their children (Medium)
- **Where:** `run.go:500-508, 560-566`.
- **Expected:** success releases the children promptly.
- **Observed:** `restart()` sleeps 3 s and enqueues the task itself; only then does `queueChildren()` run.
- **Schedule:** `a: {sh: "true", restartPolicy: Always}`, `c` depends on `a`. `c` is always delayed at least 3 s. The main
  loop has already launched the next run of `a`, which waits on `node.mu`. If that run sets `waiting` before the
  child event is handled, `c` is blocked and the event is dropped. This race can recur on every cycle.

### S12. Skip check uses the newest target, not the oldest (Medium)
- **Where:** `types/task.go:189-201`.
- **Expected:** skip only if *all* targets are newer than the newest source (`types/task.go:83, 171`).
- **Input:** target `t1` mtime 10, source mtime 20, target `t2` mtime 30. `latestTarget`=30 > 20, so the task is
  skipped although `t1` is stale.

### S13. Skip check ignores the contents of watched directories (Medium)
- **Where:** `types/task.go:179-187`, versus the recursive watch at `run.go:127-139`.
- **Expected:** editing a file under a watched directory makes the task stale.
- **Observed:** only the directory's own mtime is read; an in-place edit does not change it.
- **Input:** `watch: src`, `targets: bin/app`; edit `src/main.go` in place. The watcher logs "changed, re-running" and
  the run is then skipped.

### S14. Watching a single file misses atomic saves and then loses the watch (Medium)
- **Where:** `run.go:143-148, 159-178`.
- **Expected:** saving a watched file re-runs the task.
- **Observed:** the watch is on the file itself, and only Write and Create are handled. Replacing the file by rename
  yields Chmod/Remove/Rename-type events for the old inode, which are ignored, and the watch is not re-added.
- **Input:** `watch: main.go`, then `mv main.go.tmp main.go`. No re-run, nor for later edits.

### S15. Host tasks get no termination grace period (Medium)
- **Where:** `proc/host.go:35, 56-61, 65-80`.
- **Expected:** SIGTERM, then SIGKILL after `terminationGracePeriodSeconds`.
- **Observed:** `exec.CommandContext` sets `Cancel` to `Process.Kill()` (`os/exec/exec.go:501-503`), so the group leader
  gets SIGKILL as soon as ctx ends, racing the SIGTERM from `stop`.
- **Input:** `command: ./server` with a SIGTERM cleanup handler; Ctrl-C or a watch re-run normally cuts cleanup off.

### S16. HTTP probe has no timeout (Medium)
- **Where:** `probe.go:30`. `http.Get` uses the default client, which has no timeout, and the request does not carry ctx.
- **Expected:** an unresponsive endpoint counts as a failure.
- **Input:** a liveness endpoint that accepts the connection and never responds. The loop blocks on that request, so
  `failures` never increases and the hung service stays "alive".

### S17. Documented lower-case task types are silently wrong (Medium)
- **Where:** `types/task.go:37` documents `"service"` or `"job"`; the constants are `"Job"`/`"Service"`
  (`types/task_type.go:6-7`). `GetType` (`task.go:204-207`) returns the raw value and `Validate` does not check it.
- **Observed:** `type: service` is run as a job (`run.go:488, 495-498`) with default policy `Never`. `type: job` is not
  `TaskTypeJob`, so `blocked()` is false while it is running (`task_node.go:129`) and it does not block children.
- **Input:** `s: {type: service, sh: ./worker}` with a dependent: the dependent is never queued while `s` runs.

## Confirmed findings: port parsing

### P1. `Unstring` and `String` use opposite orders (High)
- **Where:** `types/port.go:43-56` reads `container:host`; `types/port.go:66` writes `host:container`.
- **Expected:** parsing and formatting are inverses. The usual Docker order, and the one `String` uses, is `host:container`.
- **Input:** `"8080:80"` parses to ContainerPort 8080, HostPort 80, and marshals as `"80:8080"`. Parsing that gives
  ContainerPort 80, HostPort 8080: swapped.
- **Effect:** for a container task, host port 80 is bound to container port 8080 (`proc/container.go:226-235`) and
  readiness probes host port 80. The mismatch is certain; which side is intended is inferred from Docker convention.

### P2. Scalar integer ports are truncated to 16 bits (High)
- **Where:** `types/ports.go:31-34`, `uint16(i)` with no range check.
- **Expected:** an error, as the string form gives (`ParseUint(..., 16)`).
- **Input:** `ports: 65616` becomes 80; `ports: 70000` becomes 4464; `ports: -1` becomes 65535.

### P3. The "running" list prints port 0 for `ports: 8080` (Low)
- **Where:** `run.go:327` uses `port.HostPort`; `types/ports.go:33` leaves it 0. `GetHostPort()` holds the default.
- **Expected:** `http://localhost:8080`. **Observed:** `http://localhost:0`. The object form with only `containerPort`
  does the same. `Ports.Less` (`ports.go:13`) also compares the raw field.

### P4. `ports: null` creates a port 0 (Medium)
- **Where:** `types/ports.go:31-34`. Unmarshalling `null` into an int succeeds and leaves 0, so `Port{0,0}` is appended.
- **Expected:** null is a no-op, as for an absent field.
- **Input:** YAML `ports:` with no value. The task becomes a Service that probes `localhost:0` and never becomes ready.
- **Evidence:** `encoding/json/decode.go:433-488` (`indirect`) still returns the Unmarshaler for a null into an addressable
  non-pointer field.

### P5. Integer lists are rejected (Low)
- **Where:** `types/port.go:31-34`, reached from `types/ports.go:21-24`.
- **Expected:** `ports: [8080]` works, since `ports: 8080` and `ports: ["8080"]` do.
- **Observed:** the element is decoded as a string, giving a JSON type error.

### P6. Several host ports for one container port: only the last survives (Low)
- **Where:** `proc/container.go:233` assigns rather than appends; `types/ports.go:59-65` has the same limit for Kubernetes.
- **Input:** `ports: [{containerPort: 80, hostPort: 8080}, {containerPort: 80, hostPort: 8081}]`. Only 8081 is bound, but
  readiness probes `Ports[0]`, 8080, so the service fails readiness.

### P7. Invalid probe ports are silently changed (Medium)
- **Where:** `types/probe.go:91-94`, `types/http_get_action.go:30-31`; the `ParseUint` error is discarded.
- **Expected:** an error.
- **Input:** `readinessProbe: "tcp://localhost:70000"` probes 65535, because `ParseUint` returns the maximum on range errors
  (`internal/strconv/atoi.go:128, 135`). `tcp://localhost` probes port 0.

## Hypotheses (not confirmed)

- **H1. `log: /dev/null` fails any task that prints (strong).** `run.go:532` returns the `Sync` error to the output copier.
  Linux `fsync` is documented to return EINVAL on files that do not support it, which should apply to `/dev/null` (and a
  terminal or pipe `/dev/stdout`); `cmd.Wait` would then return an error. `types/task.go:41` recommends `/dev/null`.
  It depends on kernel behaviour that I did not test.
- **H2. Late probe callbacks.** `probe.go:22` checks ctx only before a probe, and the callbacks do not recheck it, so a probe
  in flight at cancellation can write `running`/`failed` over the next run's phase and queue children. Probes also continue
  during the hook and the 3 s restart delay, when a dead service may be marked `running` if another process has the port.
- **H3. Stale phase on re-run.** The main loop starts a run (`run.go:374-386`) but the goroutine sets `waiting` later. Until
  then a re-queued parent still reads `succeeded`, so a child may start, or kit may exit as completed.
- **H4. Watcher stops after an error.** `run.go:155-179` never reads `watcher.Errors`, which is unbuffered; fsnotify's
  `sendError` blocks until it is read. An inotify queue overflow should therefore end watching for that task silently.
- **H5. Orphaned processes at exit.** `host.stop` runs in a goroutine that `wg` does not track. If the leader dies and its
  children do not hold the output pipes, kit can exit before the delayed SIGKILL (`proc/host.go:56-62, 75-76`).
- **H6. Service with `restartPolicy: Never`.** It is removed from `pendingTasks` as soon as it is `running`
  (`run.go:299-309`), so kit exits and stops it when it is the only requested task. This may be intended.
- **H7. TCP probe connections are not closed** (`probe.go:27`). They stay open until garbage collection finalises them.

## Scope and limits
Reviewed: `run.go`, `dag.go`, `dispatch.go`, `task_node.go`, `probe.go`, `terminal.go`, log helpers, `util`, `verified`,
`types`, and `proc` as called by the scheduler. `server.go` was read only for its interaction with the scheduler;
`index.html` was only searched for port use. No defect was found in cycle detection or subgraph selection.
Severity is my judgement.

Two tool outputs were too long and the harness saved copies outside this directory; I did not open those copies and
re-read the sources in smaller parts. Outside this directory I read only the Go installation and the module cache
(and one `ls` of `/usr/share/man/man2/fsync*`, which matched nothing; that path is outside the permitted locations).

## Commands run
Loops of the form `for f in ...; do echo "=== $f"; cat -n $f; done` are abbreviated as `cat -n <files>`.
`W=/home/user/w-8e6c0115`, `R=/usr/local/go1.27.5/src`, `M=/root/go/pkg/mod`,
`F=$(ls -d $M/github.com/fsnotify/fsnotify@v1.6.1* | head -1)`.

1. `cd $W && cat TASK.md && ls -laR . | head -100`
2. `cd $W/internal && cat -n run.go`
3. `cd $W/internal && cat -n dag.go task_node.go dispatch.go probe.go func_writer.go log_writer.go util/*.go verified/*/*.go types/{port,ports,task,tasks,strings}.go types/workflow*.go types/{spec,lifecycle,task_type}.go` (output truncated)
4. `cd $W/internal && cat -n server.go terminal.go proc/*.go types/env*.go types/{probe,http_get_action,tcp_socket_action}.go types/volume*.go types/{named_task,host_path}.go` (output truncated)
5. `cd $W/internal && cat -n dag.go task_node.go dispatch.go probe.go func_writer.go log_writer.go util/*.go verified/*/*.go | tail -n +60`
6. `cd $W/internal && cat -n types/{port,ports,task,tasks,strings}.go types/workflow*.go types/{spec,lifecycle}.go`
7. `cd $W/internal && cat -n types/{probe,http_get_action,tcp_socket_action}.go terminal.go proc/{proc,host,noop}.go types/env*.go`
8. `cd $W/internal && cat -n proc/container.go; tail -n +67 server.go`
9. `cd $W/internal && cat -n proc/kubernetes.go`
10. `cd $W && cat -n internal/types/task_type.go internal/types/named_task.go internal/types/metadata.go && grep -nE '^go |^toolchain|fsnotify|x/sync|sigs.k8s.io/yaml' go.mod && grep -rnE 'OnFailure"|"Never"|"Always"|GetRestartPolicy|tla/' internal --include=*.go; grep -nE 'hostPort|containerPort|"ports|\.ports' internal/index.html | cut -c1-200; go version; go env GOROOT GOMODCACHE`
11. `ls -d $M/github.com/fsnotify/*; grep -nE 'Errors +chan|make\(chan|func \(w \*Watcher\) sendError' -A8 $F/backend_inotify.go | head -70; grep -n 'IN_Q_OVERFLOW' -A4 $F/backend_inotify.go`
12. `grep -nE 'func CommandContext' -A14 $R/os/exec/exec.go; grep -n 'func (c \*Cmd) watchCtx' -A45 $R/os/exec/exec.go`
13. `ls $R/encoding/json; grep -n 'func indirect(' -A60 $R/encoding/json/decode.go | head -80`
14. `grep -n 'maxVal' $R/strconv/*.go $R/internal/strconv/*.go 2>/dev/null | head`
15. `grep -n 'func (s \*Weighted) Acquire' -A45 $M/golang.org/x/sync@v0.22.0/semaphore/semaphore.go`
16. `grep -n 'func (cw \*\|func (c \*Cmd) Start' $R/os/exec/exec.go; grep -n 'ctx.Err\|<-c.ctx.Done' -B3 -A6 $R/os/exec/exec.go | head -60; grep -n 'func (f \*File) Sync' -A12 $R/os/file_posix.go; grep -n 'func validOptionalPort' -A15 $R/net/url/url.go; ls /usr/share/man/man2/fsync* 2>/dev/null`
17. `cd $W && cat > REPORT.md <<'EOF' ...` (wrote this report), then `ls -la $W && tail -n 3 $W/REPORT.md`
