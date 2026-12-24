# Audit: scheduler and port parsing

**Technique:** manual code review only. Nothing was compiled or run, and no tests or models were added.
"Confirmed" means *the defect follows directly from the code by reading*; no finding was reproduced at runtime.
Claims about library behaviour (`encoding/json`, `sync.Mutex`, `x/sync/semaphore`, `os/exec`) come from knowledge of
their documented behaviour; their sources were not consulted. Paths are relative to `internal/`.

## Requirement summary

| # | Requirement | Verdict | Findings |
|---|---|---|---|
| 1 | Newer run abandons all earlier active/queued runs | **Violated** | F1 (also F7, F9) |
| 2 | Every shared slot returned however the run ends | **Violated** (semaphores; the mutex is deferred and OK) | F2 |
| 3 | Any dependency cycle refused before anything runs | **Violated** | F3 |
| 4 | Default readiness uses the host-reachable port | **Violated** | F4 |
| 5 | Unready service not made ready by output after quiet | **Violated** | F5 (also F6) |

## Confirmed: requirement violations

### F1. Queued runs cannot be cancelled, so superseded runs still execute
- **Where:** `run.go:368` (`doCancel`), `run.go:377-381` (lock, then `setCancel`); `task_node.go:105-116`.
- **Expected:** requesting run C abandons every earlier run, active or queued.
- **Observed:** a run creates and registers its cancel function only *after* taking `node.mu`. While it is queued on the
  lock, `node.cancel` still belongs to the previous run (or is the initial no-op), so `doCancel` cannot reach it.
- **Schedule** (service `api` with `watch`, slow to stop):
  1. Run A is active. Change 1: the main loop cancels A and spawns B, which blocks at line 377.
  2. Change 2, before A exits: `doCancel` cancels A *again* and spawns C, which also blocks at line 377.
  3. A exits. B gets the lock, registers its cancel function and runs. Nothing will cancel it.
  4. B is a service, so it does not end; C, the newest run, waits indefinitely. For a job, B runs in full and then C runs.
- **Also:** `sync.Mutex` does not promise FIFO, so C may run *before* B, leaving the stale run as the last one. The same
  gap exists with no A at all: two requests handled before the first goroutine reaches line 381 both run.
- **Evidence:** the only post-lock check (`run.go:389`) tests a context derived from the workflow context, so it detects
  shutdown, not supersession.
- **Fix direction:** create the context and register cancel in the main loop, before spawning the goroutine.

### F2. Semaphore slot leaks on cancellation and on log-file failure
- **Where:** acquired at `run.go:446`; the only release is `run.go:540-542`. Returns that skip it: `run.go:535-538`
  (cancelled) and `run.go:499-503` (`os.Create` failed).
- **Expected:** the slot is returned on every exit path.
- **Observed:** both early returns keep the slot for the life of the process. The mutex, by contrast, uses `defer` (line 439).
- **Input 1:** `semaphores: {db: 1}`; task `a` has `semaphore: db` and `watch: [src]`. Edit `src` while `a` runs. The old run
  returns at 537 without releasing; the new run blocks at 446 forever, as does every other `db` task.
- **Input 2:** the same task with `log: /no/such/dir/x.log`: it fails at 501 and the slot is lost.
- **Also triggered by** a liveness/readiness failure, which calls `cancel()` (lines 459, 471).
- **Fix direction:** `defer sema.Release(1)` right after a successful acquire, or an equivalent single release on all paths.
  Note a plain defer would also hold the slot during the 3 s `restart()` wait, which the current code does not.

### F3. Cycles not reachable from a parentless node are missed
- **Where:** `dag.go:68-69` (`len(d.Parents[name]) == 0 && ...`); caller `run.go:62`.
- **Expected:** any cycle is refused with an error before anything runs.
- **Observed:** the search starts only at nodes with no parents. A cycle with no acyclic ancestor is never visited.
- **Inputs:**
  - `a: {dependencies: [b]}`, `b: {dependencies: [a]}`, or the self-dependency `a: {dependencies: [a]}`: no start node
    exists, so `findCycle` returns nil. Requesting `a` queues no root event (`run.go:92-96`), and the loop waits
    until interrupted, with no error.
  - The same `a`/`b` pair plus an independent `c`, requesting `c`: `c` runs although the workflow contains a cycle.
- **Contrast:** `r -> a -> b -> a` *is* detected, because `r` is a root; tests of only that shape would miss this.
- **Fix direction:** drop the `len(d.Parents[name]) == 0` condition.

### F4. Default readiness probe uses the container port
- **Where:** `types/task.go:111` (`Port: t.Ports[0].ContainerPort`); dialled as `localhost:<port>` at `probe.go:27`.
- **Expected:** probe the host port, `t.Ports[0].GetHostPort()`.
- **Observed:** probes the container port on the host.
- **Input:** `image: nginx`, `ports: "80:8080"` (container 80, host 8080: `types/port.go:42-56`, bound that way at
  `proc/container.go:226-235`). The probe dials `localhost:80`. If nothing listens there, the healthy service is failed
  and cancelled after 20 failures at 5 s intervals (`types/probe.go:130-142`). If something unrelated listens on 80,
  the service is declared ready too early.

### F5. Output after a stall promotes a never-ready service to "running"
- **Where:** `task_node.go:71` (`strings.HasSuffix(n.Message, "starting")`); message built at `task_node.go:59`;
  called from `run.go:510`.
- **Expected:** a service stalled while `starting` returns to `starting`.
- **Observed:** the message is `"starting with no output for 30s or more"`. It *begins* with the phase, so `HasSuffix`
  is always false and the phase always becomes `running`.
- **Schedule:** service S (`ports: 8080`) is silent for 30 s, then prints one line at 31 s before opening the port.
  `starting -> stalled -> running`. `phase.Blocked("running", false)` is false, so S no longer blocks dependants, and
  the main loop counts it complete (`run.go:294-297`).
- **Consequence:** if child X depends on S and on job J, J finishing now queues X, and X starts with S not ready. If S is the
  only requested task and has `restartPolicy: Never`, the workflow exits as "completed" (`run.go:308-312`).
- **Fix direction:** `HasPrefix`, or better, store the pre-stall phase in a field.

## Confirmed: other defects

### F6. A service stalled while starting is already treated as ready, with no output at all
- **Where:** `verified/phase/phase.go:10-11`; `run.go:294-297`; `task_node.go:56-60`; also `terminal.go:55-59`.
- **Expected:** a service that has never been ready keeps blocking dependants.
- **Observed:** `starting` and `running` both collapse to `stalled`, which is non-blocking and "complete" for services.
- **Schedule:** as F5, but S prints nothing. At 30 s S is `stalled`; when J finishes at 40 s, X starts.
- **Distinct from F5:** correcting `unstall` alone does not fix this. The pre-stall phase must be considered.

### F7. A run abandoned while waiting for a semaphore is reported as failed
- **Where:** `run.go:446-449`.
- **Expected:** `cancelled`, as at `run.go:535-537`.
- **Observed:** `Acquire` returns the context error and the run is marked `failed`.
- **Schedule 1 (shutdown):** job `b` waits for a slot held by `a`; the user presses Ctrl-C. `b` becomes `failed`, so
  `RunSubgraph` returns `failed tasks: [b]` (`run.go:253, 261-264`) although nothing failed.
- **Schedule 2 (supersession; timing-dependent):** a watched file re-triggers waiting job `b`. The abandoned run sets `failed`
  and sends the poison pill. If the main loop handles it before the new run sets `waiting`, the default `Never` policy
  cancels the **whole workflow** (`run.go:283-285`).

### F8. Probe failure cancels the task and never restarts it
- **Where:** `run.go:456-460`, `run.go:469-472`, with `run.go:535-538`.
- **Expected:** "it will be restarted if not [alive]" (`types/task.go:47`, `types/probe.go:11`); services default to
  `restartPolicy: Always`.
- **Observed:** the callback sets `failed` and calls `cancel()`. `p.Run` returns, the `Canceled` branch overwrites `failed`
  with `cancelled` and returns before the restart code at 544-548.
- **Input:** a service with `livenessProbe: tcp://localhost:8080?failureThreshold=1` that closes its port. It is killed, stays
  `cancelled`, and is not listed as a failure at shutdown.

### F9. An abandoned run's probe can still change the node's status
- **Where:** `probe.go:21-57` (context checked only before the request; `http.Get`/`net.Dial` take no context; no recheck
  before `callback`); callbacks at `run.go:456-473`.
- **Expected:** once abandoned, a run no longer affects task state.
- **Observed:** a probe in flight at cancellation still invokes its callback on the shared node.
- **Schedule:** HTTP readiness probe, `failureThreshold: 1`, GET in flight. A file change cancels run A; its process dies; the GET
  returns an error; the callback writes `failed` over A's `cancelled` or the new run's `waiting`/`starting`. With
  `restartPolicy: Never` this can end the workflow. In the opposite case, a late success marks the new run `running` and
  queues children. Timing-dependent, but no code prevents it.

### F10. A configured readiness probe is ignored for start-up when the service has no `ports`
- **Where:** `run.go:477-483`.
- **Expected:** a service with a readiness probe stays `starting` until it passes.
- **Observed:** the branch tests `t.Ports != nil`, not whether a probe exists. It sets `running` and queues children at once.
- **Input:** `s: {sh: ./serve, readinessProbe: "tcp://localhost:8080"}` (a service by `types/task.go:206`), with
  `x: {dependencies: [s]}`. `x` starts before the first probe, then is queued **again** when the probe passes
  (the generation has advanced), cancelling and restarting it if still running.

### F11. One transient readiness failure restarts all dependants
- **Where:** `probe.go:45-57`; `run.go:466-468`; `dispatch.go:16-26`.
- **Expected:** failures below `failureThreshold` do not change state (`types/probe.go:21-24`: the success threshold applies
  "after having failed").
- **Observed:** a single failure resets `successes` to 0, so the next success hits the threshold again and re-invokes the ready
  callback. That increments the generation, so `fresh` accepts the event and `doCancel` kills each child.
- **Input:** default thresholds; probe results ok, error, ok. The service was never declared failed, yet every child reruns.

### F12. Integer `ports` values are silently truncated
- **Where:** `types/ports.go:31-33` (`uint16(i)` with no range check).
- **Expected:** an error, as the string form gives via `ParseUint(..., 16)` (`types/port.go:44, 54`).
- **Observed / input:** `ports: 70000` becomes 4464; `ports: 65536` becomes 0; `ports: -1` becomes 65535.

### F13. `ports: null` creates port 0
- **Where:** `types/ports.go:31-34`.
- **Expected:** null means no ports (the `encoding/json` convention is that null is a no-op for `UnmarshalJSON`).
- **Observed:** decoding `null` into an `int` succeeds leaving 0, so `Port{ContainerPort: 0}` is appended.
- **Input:** `{"sh": "make", "ports": null}` (an empty `ports:` key in YAML). The job is reclassified as a service
  (`types/task.go:206`), restarts `Always`, and is probed on port 0.

### F14. The "all running" message prints port 0
- **Where:** `run.go:321` uses raw `port.HostPort` rather than `GetHostPort()`.
- **Input:** `ports: 8080` leaves `HostPort` unset (`types/ports.go:33`), so it prints `http://localhost:0`; expected `:8080`.
  `{"containerPort": 8080}` does the same. Display only.

### F15. `restartPolicy: Always` jobs release their dependants only after the restart delay
- **Where:** `run.go:552-556`: `restart()` blocks for 3 s and queues the node's own rerun *before* `queueChildren()`.
- **Expected:** success makes dependants eligible at once.
- **Observed / input:** job `a` (`restartPolicy: Always`) with child `b`: `b` is queued 3 s late, after `a`'s rerun event.
  If the new run of `a` sets `waiting` before the main loop handles `b`'s event, `b` is dropped as blocked for that round
  (the last part is timing-dependent; the delay is not).

### F16. TCP probe connections are never closed
- **Where:** `probe.go:27` discards the `net.Conn`.
- **Expected:** close after each successful dial.
- **Observed:** each success (every 5 s by default, for the task's whole life) leaves a connection open until garbage
  collection finalises it. This can occupy connection slots in the probed service.

## Hypotheses (not confirmed)

- **H1. Lower-case task types.** `types/task.go:37` documents `"service"`/`"job"`, but the constants are `"Service"`/`"Job"`
  (`types/task_type.go`) and nothing validates. `type: service` would be run as a job that never blocks dependants while
  running. Whether lower case is meant to be accepted, or is rejected by a schema elsewhere, is not visible here.
- **H2. One container port on two host ports.** For `["80:8080", "80:8081"]`, `proc/container.go:233` and `types/ports.go:62`
  overwrite, keeping only 8081. It is unknown whether this is meant to be supported.
- **H3. Integers inside a port list.** `ports: [8080]` is rejected, since `types/port.go:31` accepts only strings or objects,
  while scalar `8080` works. Possibly intended.
- **H4. Hung HTTP probes.** `probe.go:30` uses the default client, with no timeout. A server that accepts but never answers would
  stop the probe counting failures. Intended timeout unknown.
- **H5. Host-process grace period (outside the main scope).** `proc/host.go:35` uses `exec.CommandContext`, whose default is to
  kill the leader immediately on cancellation, so the SIGTERM and grace period in `stop` probably do not benefit it.

## Checked, no defect found

- String port parsing: `"8080"`, `"80:8080"`, out-of-range, empty-part and three-part inputs are handled or refused.
- Unknown dependencies, requested tasks and skipped tasks are refused before anything runs (`run.go:28-60`).
- `Mutex` release is deferred immediately after acquisition.
- `fresh`/`record` suppress the duplicate start when two parents finish before the child is handled.
- Shutdown drains `events` and `statusEvents` until task goroutines finish.

## Limitations

No execution, so timing-dependent parts (marked above) have no observed frequency. `proc/` was read mainly for its interaction
with the scheduler; it was not audited in depth. No production file was changed.

## Commands run

All via the shell; `W=/home/user/w-15fa7bcb`.

1. `cd $W && cat TASK.md && ls -laR . | head -100`
2. `cd $W/internal && cat -n run.go`
3. `cd $W/internal && for f in dag.go dispatch.go task_node.go probe.go log_writer.go func_writer.go util/*.go verified/*/*.go proc/proc.go proc/host.go proc/noop.go server.go terminal.go color.go; do echo "== $f"; cat -n $f; done`
4. `cd $W/internal && for f in types/*.go; do echo "== $f"; cat -n $f; done` (output truncated by the tool; re-read in 6 and 7)
5. `cd $W/internal && cat -n proc/container.go proc/kubernetes.go; cat -n ../go.mod | head -40` (truncated; re-read in 8 to 10)
6. `cd $W/internal/types && for f in port.go ports.go probe.go tcp_socket_action.go http_get_action.go spec.go strings.go; do echo "== $f"; cat -n $f; done`
7. `cd $W/internal/types && for f in task.go task_type.go tasks.go workflow.go workflow_v1.go env_vars.go envfile.go environ.go; do echo "== $f"; cat -n $f; done`
8. `cd $W/internal/proc && cat -n container.go | tail -n +43`
9. `cd $W/internal/proc && sed -n '30,260p' kubernetes.go | cat -n | head -c 14000`
10. `cd $W/internal/proc && cat -n kubernetes.go | sed -n '260,480p'; sed -n 1,30p ../../go.mod`
11. `cd $W && grep -rnE "HostPort|GetHostPorts|sort\.|Semaphore|semaphores|GetReadinessProbe|doCancel|setCancel|unstall|markStalled" internal --include=*.go`
12. `cd $W && cat > REPORT.md <<'EOF' ...` (wrote this report), then `ls -l REPORT.md && tail -3 REPORT.md`

For commands 4 and 5 the tool harness itself saved the full output outside this directory; those copies were not opened.
