# Audit: scheduler and port parsing

Technique: manual code review only. Nothing was built, run or tested, and no production file was changed.
"Confirmed" means the defect follows from the source by direct reading (plus the standard library or
module-cache source where cited). It does not mean it was reproduced. "Observed" describes what the
code does as read. Line numbers refer to the files as supplied.

Paths are relative to `internal/`.

## Summary

| # | Severity | Location | Defect |
|---|---|---|---|
| S1 | High | run.go:349-355 | Only the last dependency decides whether a task is blocked |
| S2 | High | run.go:466-486, 546-549 | Probe failure is overwritten by "cancelled": no restart, and exit is reported as success |
| S3 | High | run.go:489-494 | Explicit readiness probe is ignored for a service without ports |
| S4 | High | verified/phase/phase.go:10-11, task_node.go:56-61 | A service that stalls while starting counts as ready |
| S5 | High | run.go:554-566 | Children run twice when a parent has an onSuccess hook |
| S6 | Medium | run.go:560-566 | Children of a `restartPolicy: Always` job are queued after its restart |
| S7 | Medium | run.go:560, 288 | `restartPolicy: OnFailure` never restarts, and the workflow hangs |
| S8 | Medium | run.go:456-459 | Cancellation while waiting for a semaphore is reported as failure |
| S9 | Medium | probe.go:45-50 | Failure threshold counts total, not consecutive, failures |
| S10 | Medium | probe.go:45-55 | One failed readiness check restarts all children |
| S11 | Medium | types/task.go:189-201 | Skip compares the newest target, not the oldest |
| S12 | Medium | types/task.go:179-187 | Skip ignores the contents of watched directories |
| S13 | Medium | run.go:159-178 | Atomic file replacement is not seen, and the watch is lost |
| S14 | Low | run.go:510-514 | Log file error bypasses restart and onFailure |
| P1 | High | types/port.go:42-60 | `host:container` is parsed the wrong way round |
| P2 | Medium | types/ports.go:31-34 | Integer ports are silently truncated to 16 bits |
| P3 | Medium | types/ports.go:31-34 | `ports: null` creates port 0 |
| P4 | Low | run.go:327 | The UI prints `localhost:0` for integer ports |
| P5 | Low | types/probe.go:91-94 | An out-of-range probe port is silently replaced |
| P6 | Low | types/port.go:31-34 | `ports: [8080]` is rejected although `ports: 8080` is accepted |
| P7 | Low | proc/container.go:233, types/ports.go:59-65 | Two host ports for one container port: only the last survives |

Defects noticed outside the requested scope are listed separately (O1-O6).

## Confirmed findings: scheduler

### S1. Only the last dependency decides whether a task is blocked (run.go:349-355)
- Expected: a task runs only when every parent is unblocked (comment at line 347).
- Observed: `blocked = parent.blocked()` overwrites the previous value on each iteration and there is no
  `break`. After the loop, `blocked` holds the result for the last parent only.
- Failing input: jobs `slow` (`sleep 60`), `fast` (`true`), and `app` with `dependencies: [slow, fast]`.
  `fast` succeeds and queues `app`. The loop gives `slow` -> true, then `fast` -> false, so `app` starts
  while `slow` is running.
- Evidence: `Parents[app]` keeps the order of `Dependencies` (run.go:58-62, 87-89; dag.go:31-34), so this
  is deterministic. The log also prints "task app is blocked by slow" and then starts it anyway. When
  `slow` later succeeds its gen increases, `fresh` returns true, and `app` is cancelled or run again.

### S2. Probe failure is overwritten by "cancelled" (run.go:466-486, 546-549)
- Expected: a task that fails its liveness probe is restarted (types/task.go:47, types/probe.go:11), and
  with policy `Never` the workflow reports failure.
- Observed: the callback sets "failed" and calls `cancel()`. `p.Run` returns, line 546 sees a cancelled
  context, sets "cancelled" and returns before the restart code. The code cannot tell a probe
  cancellation from a user or shutdown cancellation.
- Failing input A: a service with default policy `Always` whose liveness probe reaches its threshold.
  It is killed, ends "cancelled", and never restarts. Kit keeps running without it.
- Failing input B: the same with `restartPolicy: Never`. The main loop sees "failed" and calls `cancel()`
  (line 288). During `wg.Wait()` the task goroutine changes the phase to "cancelled", so `failures` is
  empty at line 267: `RunSubgraph` returns nil and the graph `onFailure` hook does not run.
- The readiness failure branch (lines 480-483) behaves the same way.

### S3. Explicit readiness probe ignored for a service without ports (run.go:489-494)
- Expected: children wait until the readiness probe succeeds.
- Observed: the branch tests only `t.Ports != nil`. Otherwise it sets "running" and calls
  `queueChildren()` immediately, even if `GetReadinessProbe()` is not nil.
- Failing input: task `api` with `command: ./server`, `readinessProbe: http://localhost:8080/ready` and no
  `ports`; task `test` depends on `api`. `test` starts before `api` is ready.
- Evidence: `GetType` makes such a task a service (types/task.go:208). When the probe later succeeds,
  line 479 calls `queueChildren()` again with a new gen, so `test` is also cancelled and restarted.

### S4. A service that stalls while starting counts as ready (verified/phase/phase.go:10-11, task_node.go:56-61)
- Expected: a service that has not passed readiness blocks its children.
- Observed: `markStalled` turns both "starting" and "running" into "stalled", and `Blocked("stalled", false)`
  returns false. The original phase survives only in the message text.
- Failing schedule: service `db` (`ports: 5432`) starts silently for 60 s; job `build` takes 40 s; `app` has
  `dependencies: [build, db]`. At about 30 s `db` becomes "stalled". At 40 s `build` queues `app`; `db` no
  longer blocks, so `app` starts 20 s before `db` is ready.
- Also affected: run.go:299-302 treats that service as complete, so kit can announce "all requested tasks
  are running", or exit as complete if the policy is not `Always`.

### S5. Children run twice when a parent has an onSuccess hook (run.go:554-566)
- Expected: one child run per set of parent completions, which is the purpose of dispatch.go:12-15.
- Observed: "succeeded" becomes visible at line 554, but `nextGen()` runs only in `queueChildren()` at
  line 566, after the lifecycle hook. In between, the parent does not block but still has its old gen.
- Failing schedule: jobs `A` and `B`; `C` has `dependencies: [A, B]`; `B` has an onSuccess hook that takes 10 s.
  1. `B` finishes: phase "succeeded", gen 0, hook running.
  2. `A` finishes and queues `C`. Neither parent blocks. `C` starts and records `{A:1, B:0}`.
  3. The hook ends, `B` gets gen 1 and queues `C`. `fresh` sees 1 > 0, so `C` is cancelled and run again
     (or run a second time if it had finished).
- Without a hook the same window exists but is very short. The skip path (lines 438-439) and the readiness
  path (lines 478-479) also publish the phase before the gen.

### S6. Children of an `Always` job are queued after its restart (run.go:560-566)
- Expected: when the job succeeds, its children are queued.
- Observed: `restart()` runs first. It waits 3 s and sends the job's own name to `events`; only then does
  `queueChildren()` send the children. The children are therefore always at least 3 s late, and the
  parent's rerun is ahead of them in the queue.
- Failing schedule: job `A` (`restartPolicy: Always`), child `B`. After 3 s the main loop handles `A` and
  starts a goroutine that waits on `node.mu`. The old goroutine queues `B` and unlocks. If the new
  goroutine sets "waiting" (line 423) before the main loop handles `B`, then `B` is blocked and the event
  is dropped. The same race repeats on each cycle.
- The delay is certain. Losing the child event depends on scheduling.

### S7. `restartPolicy: OnFailure` never restarts, and the workflow hangs (run.go:560, 288)
- Expected: `OnFailure` is a documented policy (types/task.go:85), so a failed run is restarted.
- Observed: only `Always` calls `restart()`, and only `Never` triggers exit on failure.
- Failing input: a job with `command: "false"` and `restartPolicy: OnFailure`. It fails once, is not
  restarted, stays in `pendingTasks`, and kit waits until interrupted.

### S8. Cancellation while waiting for a semaphore is reported as failure (run.go:456-459)
- Expected: a cancelled wait ends as "cancelled", as at lines 546-549.
- Observed: every `Acquire` error, including `context.Canceled`, sets "failed".
- Failing input: `semaphores: {s: 1}`, with service `A` holding `s` and job `B` waiting for it. On Ctrl-C, `B`
  becomes "failed", so kit returns `failed tasks: [B]` and runs the graph `onFailure` hook.
- Second schedule: a watched file of `B` changes while it waits. The old run sets "failed" and sends a
  poison pill. If the main loop reads that phase before the new run sets "waiting", line 288 shuts down
  the whole workflow (the default job policy is `Never`).

### S9. Failure threshold counts total failures (probe.go:45-50)
- Expected: "Minimum consecutive failures" (types/probe.go:23).
- Observed: a failure resets `successes`, but a success never resets `failures`.
- Failing input: a liveness probe with `failureThreshold: 3` and results F S S F S S F. There are never two
  consecutive failures, but the third one kills the service. With the default of 20, any long-lived
  service with occasional failures is eventually killed. Because of S2 it then stays down.

### S10. One failed readiness check restarts all children (probe.go:45-55)
- Expected: a single failure below `failureThreshold` does not change the readiness state.
- Observed: the loop keeps no ready/not-ready state. One failure resets `successes` to 0, so the next
  success equals `successThreshold` again and repeats the ready callback. That calls `queueChildren()`
  (run.go:479), increases the gen and defeats `fresh`.
- Failing input: a service with `ports: 8080`, default thresholds and results S F S. A running child is
  cancelled and restarted, and a finished migration job runs again.

### S11. Skip compares the newest target (types/task.go:189-201)
- Expected: skip only if all targets are newer than the newest source (comment at line 171).
- Observed: `latestTarget` is the maximum target time, so one new target hides stale ones.
- Failing input: target `a` modified at 10:00, source at 11:00, target `b` at 12:00. The task is skipped
  although `a` is stale. The oldest target should be compared.

### S12. Skip ignores the contents of watched directories (types/task.go:179-187)
- Expected: a changed file in a watched directory makes the targets stale. The watcher supports
  directories recursively (run.go:127-142).
- Observed: `Skip` stats only the directory itself. Editing an existing file in place does not change the
  directory's modification time.
- Failing input: `watch: src`, `targets: bin/app`. Build, then edit `src/main.go` in place. The watcher logs
  "changed, re-running", and the new run is then skipped because `bin/app` is newer than `src`.

### S13. Atomic file replacement is not seen, and the watch is lost (run.go:159-178)
- Expected: saving a watched file re-runs the task.
- Observed: a single file is watched directly (line 145), and only Write and Create events are handled.
  An editor that saves by renaming a temporary file over the original produces neither on that watch.
  The watch belongs to the replaced inode, and nothing adds it again.
- Failing input: `watch: config.yaml`, saved by write-to-temporary and rename. There is no re-run for this
  save or any later one.
- Evidence: the pinned fsnotify documents exactly this at `backend_inotify.go:246-254`.

### S14. Log file error bypasses restart and onFailure (run.go:510-514)
- Expected: this failure is handled like any other task failure.
- Observed: the code sets "failed" and returns before the hook and restart code.
- Failing input: a service with `log: missing-dir/x.log`. It fails once, is not restarted in spite of
  `Always`, its `onFailure` hook does not run, and kit waits indefinitely.

## Confirmed findings: port parsing

### P1. `host:container` is parsed the wrong way round (types/port.go:42-60)
- Expected: `8080:80` means host 8080, container 80. `Port.String()` writes `host:container` (line 66), so
  `Unstring` must read the same order.
- Observed: `parts[0]` goes to `ContainerPort` and `parts[1]` to `HostPort`.
- Failing input: `ports: "8080:80"` gives `{ContainerPort: 8080, HostPort: 80}`, and `String()` returns
  `80:8080`. Parse followed by print does not round-trip.
- Impact: Docker publishes host 80 to container 8080 (proc/container.go:227-235), Kubernetes forwarding is
  also reversed (proc/kubernetes.go:337, 375), and the default readiness probe dials 80
  (types/task.go:113). Single-value ports are not affected.

### P2. Integer ports are silently truncated (types/ports.go:31-34)
- Expected: a value outside 0-65535 is an error, as it is for strings.
- Observed: the value is read as `int` and converted with `uint16(i)`, without a range check.
- Failing input: `ports: 65616` becomes port 80; `ports: -1` becomes 65535. The string `"65616"` is rejected
  by `ParseUint(..., 16)`.

### P3. `ports: null` creates port 0 (types/ports.go:31-34)
- Expected: null, or an empty `ports:` key in YAML, means no ports.
- Observed: unmarshalling `null` into an `int` succeeds and leaves 0, so `Port{ContainerPort: 0}` is appended.
- Failing input: `{"ports": null, "command": "true"}`. `len(Ports)` is 1, so the job becomes a service with
  policy `Always` and a readiness probe on port 0.
- Evidence: `encoding/json` calls `UnmarshalJSON` for null on a non-pointer field (`decode.go:864-868`).
  The YAML loader is not in this directory; the JSON input is enough to trigger the defect.

### P4. `localhost:0` is printed for integer ports (run.go:327)
- Expected: the effective host port.
- Observed: the message uses `port.HostPort`, not `port.GetHostPort()`. The integer path (types/ports.go:33) and
  the object form without `hostPort` leave `HostPort` at 0.
- Failing input: `ports: 8080` prints `http://localhost:0`. `Ports.Less` (types/ports.go:13) reads the raw field
  too, but nothing in this directory sorts ports.

### P5. An out-of-range probe port is silently replaced (types/probe.go:91-94)
- Expected: an invalid port is an error.
- Observed: `parsePort` discards the error. On a range error `ParseUint` returns the maximum value for the
  bit size, so the port becomes 65535. A missing port becomes 0.
- Failing input: `tcp://localhost:70000` probes 65535, and `tcp://localhost` probes 0. `url.Parse` checks only
  that the port consists of digits. `HTTPGetAction.Unstring` has the same pattern
  (types/http_get_action.go:30).
- Related: `Probe.Unstring` (types/probe.go:80-87) also discards errors for the query parameters, and
  `period=500ms` truncates to 0 seconds, which then means the 5 s default.

### P6. `ports: [8080]` is rejected (types/port.go:31-34)
- Expected: the integer form that is valid as a scalar is also valid in a list.
- Observed: `Port.UnmarshalJSON` accepts only an object or a string.
- Failing input: `{"ports": [8080]}` returns "cannot unmarshal number into Go value of type string", while
  `{"ports": 8080}` is accepted. If the restriction is deliberate, this is only an inconsistency.

### P7. Two host ports for one container port (proc/container.go:233, types/ports.go:59-65)
- Expected: both host ports are published.
- Observed: `portBindings[port] = ...` replaces the previous binding, and `Ports.Map()` is keyed by container
  port, so Kubernetes forwarding loses one as well.
- Failing input: `[{containerPort: 80, hostPort: 8080}, {containerPort: 80, hostPort: 8081}]` publishes
  only 8081. The readiness probe dials the first port, 8080, so the service never becomes ready.

## Confirmed findings outside the requested scope

- **O1. Host tasks get no grace period (proc/host.go:35, 56-61).** `exec.CommandContext` sends SIGKILL to
  the process as soon as the context ends (`os/exec/exec.go:501-503`), at the same time as `stop` sends
  SIGTERM and waits for the grace period. Input: `command: ./server` with a SIGTERM handler and
  `terminationGracePeriodSeconds: 30`, then Ctrl-C. Expected 30 s to shut down; the server can be killed
  at once. With `sh`, this applies to the shell itself; its children do get the grace period.
- **O2. Kubernetes delete loop ignores cancellation (proc/kubernetes.go:242-248).** It ends only on NotFound.
  After cancellation `Get` returns a context error, so it loops for ever and `wg.Wait()` blocks shutdown.
  Input: a changed manifest for a resource held by a finalizer, then Ctrl-C.
- **O3. Nil map panic (proc/kubernetes.go:188-192, 199-203).** `NestedMap` returns a nil map when the field is
  absent, and the code writes to it. Input: a Deployment without `spec.selector.matchLabels`. Kit panics
  instead of reporting an invalid manifest.
- **O4. `/events` hangs with more than 100 tasks (server.go:72-77).** All nodes are sent to a channel of
  capacity 100 before anything reads it, so the handler blocks on node 101.
- **O5. The last line without a newline is lost on the terminal (log_writer.go:25-32).** The buffer is never
  flushed. `printf foo` is not shown as output; it is instead joined to the next status line.
- **O6. TCP probe connections are not closed (probe.go:27).** `net.Dial`'s connection is discarded on every
  probe, so it stays open until garbage collection.

## Hypotheses (not confirmed)

- **H1. `log: /dev/null` makes tasks fail (run.go:528-534).** Every write is followed by `file.Sync()`, and its
  error is returned to the output copier. On Linux I expect `fsync` on `/dev/null` to return EINVAL, so
  `cmd.Wait` would return an error for a successful command. types/task.go:41 documents `/dev/null` as
  valid. The Go side is clear from the source; the kernel result was not checked.
- **H2. A `Never` service stops as soon as it is ready (run.go:299-318).** If all requested tasks are services
  with `restartPolicy: Never`, `pendingTasks` becomes empty when they are running, and kit cancels them.
  The behaviour is clear from the code, but whether it is intended is not.
- **H3. `type: service` in lower case (types/task.go:37, 204-207; types/task_type.go:6-7).** The documentation uses
  lower case but the constants are `Service` and `Job`, with no normalisation. A lower-case service would
  be run as a job with policy `Never`. A schema check outside this directory may reject it earlier.
- **H4. A late probe callback changes a newer run (probe.go:21-56).** The context is checked before the probe,
  not after it. A slow HTTP probe that returns after cancellation could set "running" or "failed" on the
  next run of the same node. This needs a narrow schedule.
- **H5. A hung server is never detected (probe.go:30).** `http.Get` has no timeout or context. A server that
  accepts connections but never answers blocks the probe loop, so no failure is counted. A timeout may
  not have been intended.
- **H6. The watcher may stop after an event overflow (run.go:155-180).** `watcher.Errors` is unbuffered and never
  read, and fsnotify's `sendError` blocks until it is read (`backend_inotify.go:177-184, 435`). A large
  burst of events could stop all later re-runs of that task.
- **H7. A run cancelled while it waits for a mutex continues (run.go:447-494).** `mu.Lock()` ignores the
  context, which is not checked afterwards. A service without ports could then briefly set "running" and
  queue its children before its process fails to start.

## Checked, no defect found

- dag.go: cycle detection and subgraph selection.
- run.go:371-401: storing the cancel function before the goroutine starts, and the early return of a cancelled run.
- run.go:229-243: draining both channels during shutdown.
- task_node.go: locking of phase, message, gen and cancel.
- verified/hook and verified/envvar.

## Limits

No execution, so timing-dependent parts (marked above) were not reproduced. Tests, the main package, the
YAML loader and the schema are not in this directory. proc/ was reviewed less deeply than the scheduler
and port parsing. No tests or models were added.

## Commands run

All were read-only. Library sources were read from the Go installation and the module cache. Two of the
`cat` outputs (types/*.go and proc/*.go) were too long, and the tool itself saved a copy outside this
directory; those copies were not opened, and the files were printed again in parts.

1. `cd /home/user/w-d225646a && cat TASK.md && ls -laR . | head -100`
2. `cd /home/user/w-d225646a/internal && cat -n run.go`
3. `cd /home/user/w-d225646a/internal && for f in dag.go dispatch.go task_node.go probe.go log_writer.go func_writer.go server.go color.go terminal.go util/*.go verified/*/*.go proc/host.go proc/noop.go proc/proc.go; do echo "=== $f"; cat -n $f; done`
4. `cd /home/user/w-d225646a/internal && for f in types/*.go; do echo "=== $f"; cat -n $f; done`
5. `cd /home/user/w-d225646a/internal && cat -n proc/container.go proc/kubernetes.go; cat ../go.mod | head -30`
6. `cd /home/user/w-d225646a/internal/types && cat -n port.go ports.go probe.go strings.go spec.go tcp_socket_action.go http_get_action.go`
7. `cd /home/user/w-d225646a/internal/types && cat -n task.go; for f in task_type tasks lifecycle workflow workflow_v1 envfile environ env_vars volume volume_mount named_task; do echo "== $f"; cat -n $f.go; done`
8. `cd /home/user/w-d225646a/internal/proc && cat -n container.go | sed -n 43,330p`
9. `cd /home/user/w-d225646a/internal/proc && cat -n kubernetes.go | sed -n 30,300p`
10. `cd /home/user/w-d225646a/internal/proc && cat -n kubernetes.go | sed -n 300,460p; cat ../../go.mod | head -30`
11. One call, with `R=$(go env GOROOT); M=$(go env GOMODCACHE); echo $R $M` and `F` set to the fsnotify module directory:
    - `grep -n -A12 'cmd.Cancel = func' $R/src/os/exec/exec.go; grep -n -A22 'case <-ctx.Done():' $R/src/os/exec/exec.go | head -50`
    - `grep -n -B3 -A3 'return maxVal, rangeError' $R/src/strconv/*.go $R/src/internal/strconv/*.go 2>/dev/null | head -40`
    - `grep -n -A8 'if decodingNull\|decodingNull && v.CanSet' $R/src/encoding/json/decode.go | head -30; grep -n -A25 'func (d \*decodeState) literalStore' $R/src/encoding/json/decode.go`
    - `grep -n -A18 'func validOptionalPort' $R/src/net/url/url.go`
    - `grep -n 'io.EOF' $R/src/encoding/csv/reader.go`
    - `F=$(ls -d $M/github.com/fsnotify/fsnotify@v1.6.1*); echo $F; ls $F`
    - `grep -n -A12 'func (w \*Watcher) sendError' $F/backend_inotify.go; grep -n 'ErrEventOverflow\|make(chan' $F/backend_inotify.go; grep -n -i -A8 'individual files\|atomic' $F/backend_inotify.go | head -40; grep -n -i 'IN_DELETE_SELF' $F/backend_inotify.go`
    - `echo` separators between these
12. `cd /home/user/w-d225646a && grep -rn 'HostPort\|sort.Sort\|Ports)' --include=*.go internal; R=$(go env GOROOT); grep -n -A20 'func NestedMap(' $(go env GOMODCACHE)/k8s.io/apimachinery@v0.27.4/pkg/apis/meta/v1/unstructured/helpers.go; grep -n -A12 'func (f \*File) Sync' $R/src/os/file_posix.go $R/src/os/file.go; grep -n -A22 'func (c \*Cmd) awaitGoroutines\|func (c \*Cmd) Wait()' $R/src/os/exec/exec.go | head -70; man 2 fsync 2>/dev/null | grep -A3 EINVAL` (the `man` part printed nothing)
13. `R=$(go env GOROOT); grep -rn -i -B2 -A3 'maximum magnitude' $R/src/strconv/*.go | head -20; grep -n -A25 'func (c \*Cmd) watchCtx' $R/src/os/exec/exec.go`
14. `cd /home/user/w-d225646a/internal/types && grep -n 'func parsePort\|port, _ :=\|successThreshold, _\|initialDelay, _\|consecutive failures\|A probe to check' probe.go http_get_action.go; grep -n 'var i int\|uint16(i)\|HostPort <\|func (p Ports) Map' ports.go; ls -la /home/user/w-d225646a` (line number check after saving this report)

REPORT.md itself was written with the file-writing tool, and any later corrections with its edit tool.
