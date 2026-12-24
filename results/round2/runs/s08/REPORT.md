# Audit: scheduler and port parsing

Technique: manual code review only. Nothing was compiled, tested or run, so "confirmed" below means
"follows from a complete trace of the code shown", not "reproduced". No test or model files were added.
No production file was changed.

## Summary against the requirements

| Requirement | Result | Findings |
|---|---|---|
| Failed only after N failed checks in a row | Violated | F1 |
| No start until all dependencies complete or ready | Violated | F2, F3, F4, F5 |
| Restart-on-failure task is started again | Violated | F6, F7, F8 |
| Port mapping round-trips | Violated | F9 |
| Skip only if every output is newer than all sources | Violated | F10, F11 |

F12-F19 are defects outside the five listed requirements.

## Confirmed findings: listed requirements

### F1. Probe failures are counted in total, not in a row
- **Where:** `internal/probe.go:45-50` (compared at line 54).
- **Expected:** a success resets the failure count (`types/probe.go:23`: "Minimum consecutive failures").
- **Observed:** the failure branch resets `successes`, but the success branch does not reset `failures`.
- **Input:** `failureThreshold: 3`, results `F S F S F`. `failures` is 3 at the fifth check, so
  `callback(false, err)` runs. The longest run of failures was 1.
- **Effect:** the liveness/readiness callback (`run.go:467-484`) marks the task failed and cancels it. Any
  long-lived service eventually hits this, even with the default threshold of 20.

### F2. Only the last dependency decides whether a task is blocked
- **Where:** `internal/run.go:348-355`, assignment at line 351.
- **Expected:** blocked if any parent is blocked.
- **Observed:** `blocked = parent.blocked()` overwrites the result of earlier parents; there is no `||` or `break`.
- **Schedule:** jobs `slow` and `fast`; `c` has `dependencies: [slow, fast]`. `fast` succeeds and queues `c`
  while `slow` is running. The loop gets `true` for `slow`, then `false` for `fast`; `c` starts.
- **Evidence:** parents keep the order of `dependencies` (`run.go:58-62`, `87-88`). The log even prints
  "task c is blocked by slow" just before starting it.

### F3. A service that stalls while starting counts as ready
- **Where:** `internal/verified/phase/phase.go:10-11`, with `internal/task_node.go:56-61`.
- **Expected:** a service that has not passed its readiness probe blocks its dependents.
- **Observed:** `markStalled` changes both `starting` and `running` to `stalled`, and `Blocked("stalled", false)`
  returns false. The earlier phase survives only in the message text.
- **Schedule:** service `s` with a port is silent and needs 60 s to listen. Job `j` takes 35 s. `c` depends on both.
  At 30 s (default timeout) `s` becomes `stalled`; at 35 s `j` queues `c`; neither parent blocks; `c` starts 25 s early.
- **Also:** `run.go:299-302` treats the same phase as complete, so kit can print "all requested tasks are running",
  or exit if the policy is not `Always`, before the service is ready.
- Independent of F2.

### F4. A readiness probe is ignored for ordering when the service has no `ports`
- **Where:** `internal/run.go:488-494`.
- **Expected:** with a `readinessProbe`, the service is ready only after the probe succeeds.
- **Observed:** the code tests `t.Ports != nil`, not whether a readiness probe exists. Without ports it sets
  `running` and calls `queueChildren()` at once, before the process is even started (`p.Run` is at line 544).
- **Input:** `s: {command: ..., readinessProbe: "http://localhost:8080/ready"}`, `c: {dependencies: [s]}`.
  `Task.GetType` (`types/task.go:208`) explicitly makes such a task a service. `c` starts immediately.
- **Also:** when the probe later succeeds, `queueChildren()` runs again and restarts `c`.

### F5. The readiness probe keeps running after the process has exited, and can mark it ready
- **Where:** `internal/run.go:475-486` with `551-562` and `500-508`.
- **Expected:** a service whose process has failed is not ready.
- **Observed:** the probe uses the run's `ctx`, which is not cancelled when `p.Run` returns. For policy `Always` it
  stays live during the `onFailure` hook and the 3 s restart delay. A success then replaces `failed` with `running`
  and queues the children.
- **Schedule:** service `s` on port 8080, `initialDelaySeconds: 1`, while another process already holds 8080.
  `s` exits with "address in use" at 0.1 s and is `failed`. At 1 s the probe reaches the other process and succeeds;
  `s` becomes `running` and its dependents start, though no process of `s` exists.

### F6. `restartPolicy: OnFailure` never restarts
- **Where:** `internal/run.go:560-562`.
- **Expected:** restart after a failure (`types/task.go:85` lists `Always, Never, OnFailure`).
- **Observed:** only `"Always"` calls `restart()`. No code handles `OnFailure`, and `Validate` does not reject it.
- **Input:** `j: {sh: "exit 1", restartPolicy: OnFailure}`. It fails once and is never started again. Kit does not
  exit either, because the exit check (`run.go:288`) needs exactly `"Never"` and `j` stays pending: it hangs.

### F7. A task that fails by probe is cancelled and never restarted
- **Where:** `internal/run.go:467-471`, `480-483`, and `545-549`.
- **Expected:** `types/probe.go:11` and `types/task.go:47`: the task "will be restarted if not" alive. Services
  default to `Always`.
- **Observed:** the callback sets `failed` and calls `cancel()`. `p.Run` returns, line 546 sees `context.Canceled`,
  overwrites the phase with `cancelled`, and returns before the hook and `restart()`. Probe cancellation is not
  distinguished from a re-run or shutdown.
- **Input:** a default-policy service with a `livenessProbe` whose endpoint starts returning 500 for
  `failureThreshold` checks. It is killed and stays `cancelled`.
- **Second path, same cause:** an `Always` service crashes by itself; its probe keeps failing in the 3 s restart delay
  (e.g. `periodSeconds: 1`, `failureThreshold: 2`). The callback's `cancel()` makes `restart()` take its `ctx.Done()`
  branch (line 502), so the pending restart is dropped.
- **Second effect, policy `Never`:** the main loop sees `failed` and shuts down, but the phase is `cancelled` by the
  time `wg.Wait()` returns. `failures` is then empty, so `RunSubgraph` returns nil and `onFailure` does not run.

### F8. Failure to create the log file bypasses the restart (low severity)
- **Where:** `internal/run.go:510-514`.
- **Expected:** policy `Always` retries after a failure.
- **Observed:** the task is set to `failed` and the goroutine returns before `restart()`.
- **Input:** a service with `log: missing-dir/s.log`. It stays failed even if the directory is created later.

### F9. Port strings are written `host:container` but read `container:host`
- **Where:** `internal/types/port.go:42-57` (read) and `62-67` (write).
- **Expected:** write then read gives the same two ports.
- **Observed:** `String` prints `GetHostPort():ContainerPort`; `Unstring` puts `parts[0]` in `ContainerPort`.
- **Input:** `Port{ContainerPort: 80, HostPort: 8080}` writes `"8080:80"`, which reads back as
  `Port{ContainerPort: 8080, HostPort: 80}`. `Port` and `Ports` JSON both use this pair.
- **Effect:** a user's Docker-style `"8080:80"` is also bound the wrong way round (`proc/container.go:226-235`).
  I infer from the Docker convention that the reader is the wrong side; the code does not state the intended format.

### F10. The skip check uses the newest output instead of the oldest
- **Where:** `internal/types/task.go:189-201`.
- **Expected:** every target newer than every source.
- **Observed:** `latestTarget` is the maximum target time, so one fresh target is enough.
- **Input:** source at 10:00, `a.out` at 09:00, `b.out` at 11:00. `Skip()` returns true although `a.out` is stale.

### F11. The skip check does not look inside watched directories
- **Where:** `internal/types/task.go:178-187`.
- **Expected:** a changed file below a watched directory counts as a newer source. Directories are supported in
  `watch`: `run.go:127-142` walks them recursively.
- **Observed:** `Skip` uses only the modification time of the directory itself, which does not change when an
  existing file in it is edited in place.
- **Input:** `watch: src`, `targets: bin/app`; build, then edit `src/main.go` in place. The watcher triggers a re-run,
  `Skip()` returns true, and the task is `skipped` with a stale output.

## Confirmed findings: other defects

### F12. One failed readiness check restarts all dependents
- **Where:** `internal/probe.go:48,52-53`, `internal/run.go:477-479`.
- **Expected:** a blip below `failureThreshold` has no effect.
- **Observed:** a failure resets `successes`, so the next success reaches the threshold again. The callback calls
  `queueChildren()`, which raises the gen; `fresh` is then true and each child is cancelled and re-run.
- **Input:** default thresholds, results `S F S`: dependents start at the first `S` and restart at the second.

### F13. A child can start before its parent's gen is raised, then be killed and run again
- **Where:** `internal/run.go:551-566` (phase set at 554, hook at 558, gen raised in `queueChildren` at 566).
- **Expected:** one child run per set of parent runs (`dispatch.go:12-15`).
- **Observed:** the parent is `succeeded` with its old gen for the whole duration of its `onSuccess` hook.
- **Schedule:** `c` depends on `a` and `b`; `a` has a 10 s `onSuccess` hook. `a` succeeds (gen 0). At 1 s `b` succeeds
  and queues `c`, which starts with `a: 0` recorded. At 10 s `a` raises its gen to 1 and queues `c`; `fresh` returns
  true, and the running `c` is cancelled and restarted.

### F14. Cancellation while waiting for a semaphore is reported as a failure
- **Where:** `internal/run.go:456-458`.
- **Expected:** `cancelled`, as at line 547; `hook.go:18` says that no hook runs on an interrupt.
- **Observed:** `Acquire` returns the context error and the task is set to `failed`.
- **Schedule:** `semaphores: {x: 1}`, two services using `x`, then interrupt kit. The waiting one becomes `failed`;
  `RunSubgraph` returns "failed tasks" and runs the graph's `onFailure` hook.

### F15. HTTP probes have no timeout
- **Where:** `internal/probe.go:30`.
- **Expected:** a service that does not answer fails its checks.
- **Observed:** `http.Get` uses the default client, which has no timeout, and does not take `ctx`.
- **Input:** a service that accepts connections but never replies. The first check blocks for as long as the
  connection stays open, so the service is never declared failed.

### F16. Numeric ports out of range are silently truncated
- **Where:** `internal/types/ports.go:31-34`.
- **Expected:** an error, as the string form gives (`ParseUint(..., 16)`).
- **Observed:** `uint16(i)` without a range check.
- **Input:** `ports: 70000` becomes container port 4464; `ports: -1` becomes 65535.

### F17. `ports: null` creates a port 0
- **Where:** `internal/types/ports.go:31-34`.
- **Expected:** no ports.
- **Observed:** `encoding/json` calls `UnmarshalJSON` for null; decoding null into an `int` succeeds and leaves 0, so
  `Port{ContainerPort: 0}` is appended.
- **Input:** `{"ports": null}` (an empty YAML `ports:` converts to this). A job becomes a service (`task.go:208`)
  with a readiness probe on port 0, which cannot succeed.

### F18. The "running tasks" list prints port 0 (low severity)
- **Where:** `internal/run.go:327`.
- **Expected:** the effective host port, from `GetHostPort()`.
- **Observed:** it prints `port.HostPort`, which is 0 when defaulted.
- **Input:** `ports: 8080` prints `http://localhost:0`.

### F19. Two host ports for one container port: only the last is kept (low severity)
- **Where:** `internal/proc/container.go:233` and `internal/types/ports.go:59-64`.
- **Expected:** both bindings, or an error.
- **Observed:** each entry replaces the previous one under the same container-port key.
- **Input:** two object-form entries, container port 80 with host ports 8080 and 8081. Only 8081 is bound.

## Hypotheses (not confirmed)

- **H1. Late probe result.** `probeLoop` checks `ctx` before a check but not before the callback. A check in flight
  when a run is cancelled could mark the cancelled run, or its successor, `running` and queue children. Needs a
  particular interleaving.
- **H2. Cancelled run continues after the mutex.** `mu.Lock()` (`run.go:447`) ignores `ctx`, and there is no
  check afterwards. A run cancelled while waiting could briefly set a port-less service `running` and queue children.
- **H3. `Always` jobs with dependents.** `restart()` queues the task before `queueChildren()` runs (`run.go:560-566`).
  If the new run sets `waiting` before the main loop handles the child event, the child is dropped for that cycle.
- **H4. Services with policy `Never` or `OnFailure`.** `run.go:299-309` counts them as finished once `running`, so kit
  exits and stops them as soon as they are ready. This may be intended.
- **H5. Graceful stop.** `proc/host.go:35` uses `exec.CommandContext`, whose default cancellation is SIGKILL. The
  main process probably does not get the SIGTERM grace period that `stop` tries to give.
- **H6. Watcher.** `watcher.Errors` is never read (`run.go:155-180`), which may block event delivery after an error.
  A single watched file replaced by rename may also stop being watched.
- **H7. TCP probe connections** (`probe.go:27`) are never closed explicitly, so descriptors may accumulate until
  garbage collection.

## Coverage and limits

- Read in full: `run.go`, `dag.go`, `dispatch.go`, `probe.go`, `task_node.go`, `server.go`, `log_writer.go`,
  `func_writer.go`, `verified/`, `util/`, `proc/container.go`, `host.go`, `proc.go`, `noop.go`, and all of `types/`
  except `metadata.go`.
- `proc/kubernetes.go`: read to line 445 only. The remaining lines (starting with `execInContainer`) were not read.
- Not read: `color.go`, `terminal.go`, `index.html`, `types/metadata.go`.
- No dependency cycle or subgraph defect was found in `dag.go`.
- Statements about `encoding/json`, `net/http`, `os/exec` and fsnotify come from knowledge of those packages; their
  sources were not consulted.
- Three early commands printed more than the tool shows, and the tool itself saved the full output outside this
  directory. I did not open those files; I printed the sources again in smaller parts.

## Commands run

All were read-only. `D` is `/home/user/w-0e6bcde0`. REPORT.md was written with the file-writing tool.

1. `cd D && cat TASK.md && ls -laR . | head -80`
2. `cd D/internal && cat -n run.go; for f in dag dispatch probe task_node; do echo "== $f"; cat -n $f.go; done`
3. `cd D/internal && for f in types/port.go types/ports.go types/probe.go types/task.go types/tasks.go types/strings.go types/http_get_action.go types/tcp_socket_action.go types/lifecycle.go types/spec.go types/workflow*.go util/*.go types/env*.go types/volume*.go types/host_path.go; do echo "== $f"; cat -n $f; done`
4. `cd D/internal && for f in proc/*.go; do echo "== $f"; cat -n $f; done; find verified -type f | xargs wc -l`
5. `cd D/internal && sed -n 55,330p run.go | cat -n | sed 's/^/ /' | awk '{n=$1+54; sub(/^ *[0-9]+\t/,""); print n"\t"$0}'`
6. `cd D/internal && awk 'NR>330{print NR"\t"$0}' run.go; for f in dag probe; do echo "== $f"; cat -n $f.go; done`
7. `cd D/internal && for f in dispatch.go task_node.go types/port.go types/ports.go types/probe.go util/*.go; do echo "== $f"; cat -n $f; done`
8. `cd D/internal && for f in types/task.go types/tasks.go types/strings.go types/http_get_action.go types/tcp_socket_action.go types/lifecycle.go types/spec.go types/workflow*.go; do echo "== $f"; cat -n $f; done`
9. `cd D/internal && awk 'NR>42{print NR"\t"$0}' proc/container.go; for f in proc/host.go proc/proc.go proc/noop.go; do echo "== $f"; cat -n $f; done`
10. `cd D/internal && cat -n proc/kubernetes.go | head -c 15500`
11. `cd D/internal && find verified -type f | xargs wc -l; for f in verified/hook/*.go server.go; do echo "== $f"; cat -n $f; done`
12. `cd D/internal && cat -n verified/phase/phase.go verified/envvar/envvar.go; for f in types/env*.go types/named_task.go types/task_type.go types/volume*.go types/host_path.go log_writer.go func_writer.go; do echo "== $f"; cat -n $f; done`
13. `cd D && grep -nE '^(go|toolchain) |fsnotify' go.mod; grep -nE 'GetHostPort|\.HostPort|"OnFailure"|"Always"|"Never"|\.Skip\(|probeLoop\(' -r internal --include=*.go`
