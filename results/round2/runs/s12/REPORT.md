# Audit: workflow scheduler and port parsing (TLA+/TLC)

No Go was run. "Confirmed" means: read in the source, and TLC produced a counterexample on a hand-written
model of those lines. It has not been reproduced on the running program. Each model also has a variant with the
suggested fix, which TLC passes within the small bounds used (2-4 runs, 3 graph nodes, sample port values).
Models are in `models/`, configs in `models/cfg/`, TLC output with full traces in `models/out/<check>.txt`.

| # | Defect | Location | Failing check | Fixed check |
|---|---|---|---|---|
| 1 | Queued or just-started run is not abandoned | run.go:368, 377-381 | sup_newest, sup_live, sup_order | sup_fixed |
| 2 | Semaphore slot leaked on cancel | run.go:535-542 | slot_cancel, slot_cancel_live | slot_fixed |
| 3 | Semaphore slot leaked when the log file cannot be created | run.go:499-503 | slot_log | slot_fixed_log |
| 4 | Cycles with no root above them are accepted | dag.go:68-69 | cycle, cycle_hang | cycle_fixed |
| 5 | Default readiness probe uses the container port | types/task.go:111 | ports_probe | ports_fixed |
| 6 | Output after a quiet period makes an unready service "running" | task_node.go:71 | ready_output, ready_output_child | ready_fixed |
| 7 | A quiet unready service alone counts as ready | phase.go:10, run.go:294 | ready_quiet_child | ready_fixed |
| 8 | Service with a readiness probe but no ports is ready at once | run.go:478-483 | ready_noports | ready_fixed_noports |
| 9 | Late probe result of an abandoned run marks the new run ready | probe.go:21-57, run.go:465-468 | stale | stale_fixed |
| 10 | Re-run while waiting for a semaphore can end the workflow | run.go:446-448, 283-285 | slot_acqfail | slot_fixed |
| 11 | Child of two parents can run twice | run.go:552/556, 416; dispatch.go:16 | gen | gen_fixed |
| 12 | Failed liveness probe never restarts the task | run.go:456-460, 535-538 | live | live_fixed |
| 13 | Integer port is truncated to 16 bits | types/ports.go:33 | ports_int | ports_fixed |
| 14 | Out-of-range probe URL port is silently changed | types/probe.go:91-94 | ports_url | ports_fixed |
| 15 | Integer port is logged as port 0 | run.go:321 | ports_log | ports_fixed |

All paths are under `internal/`. Defects 1-8 break the listed requirements (9 is also a readiness/abandonment breach);
10-15 are further defects, judged against the code's own comments or plain correctness.

## Confirmed: listed requirements

### 1. An earlier queued run is not abandoned (run.go:368, 377-381)
- Expected: a new request abandons all earlier active or queued runs; only the newest executes.
- Observed: `doCancel` calls the one cancel function stored in the node. A run stores its own only after it
  gets `node.mu`, so a queued run, or one that has the lock but has not reached line 381, cannot be cancelled.
- Schedule: run 1 is executing and slow to stop. File change: run 1 cancelled, run 2 queues. Second file change: `doCancel`
  cancels run 1 again, run 3 queues. Run 1 ends; run 2 installs a fresh context and executes in full.
  If the task is a service, run 2 does not end and run 3 never executes.
- Evidence: `sup_newest` (minimal case, two rapid requests: run 1 executes uncancelled after run 2 was requested);
  `sup_live` (newest run never executes). Both hold with a strictly FIFO lock. `sup_order`: without FIFO, an older
  run can start after a newer one, so stale work can finish last.
- Fix: create the context and store its cancel in the main loop, before starting the goroutine.

### 2. Cancelled run keeps its semaphore slot (run.go:535-542)
- Expected: the slot is returned however the run ends.
- Observed: the cancelled branch returns at 537, before `Release` at 541. The mutex is safe (`defer`).
- Input: `semaphores: {db: 1}`, a watched task with `semaphore: db`. Change a watched file while it runs. The re-run
  waits for ever at "waiting for semaphore", as does every other user of `db`. A liveness or readiness failure
  leaks the slot in the same way, because it cancels the run.
- Evidence: `slot_cancel` (slot held after the end), `slot_cancel_live` (next run stuck).
- Fix: `defer sema.Release(1)` straight after a successful `Acquire`. This also fixes 3.
  If the slot should be free during the 3 s restart wait, as now, release once before that wait instead.

### 3. Log-file failure keeps the slot (run.go:499-503)
- Expected: as 2. Observed: a failed `os.Create` returns with the slot held.
- Input: `semaphore: db`, `log: missing-dir/x.log`. The task fails, and other tasks using `db` can block for ever.
- Evidence: `slot_log`. This is a separate exit path: fixing only the cancelled branch leaves it.

### 4. Some dependency cycles are accepted (dag.go:68-69)
- Expected: any cycle is refused with an error before anything runs.
- Observed: the search starts only at nodes without parents. A cycle that no such node reaches is never visited.
- Input: `a` depends on `b`, `b` depends on `a`; or `a` depends on itself. If `a` or `b` is requested, no error is given,
  no task is queued, and the main loop waits until interrupted. If an unrelated task `c` is also requested, `c` runs.
- Evidence: `cycle` (all 512 graphs on 3 nodes; the trace has a self-loop on `a`), `cycle_hang` (accepted graph with no
  startable task). `cycle_noalarm`: no acyclic graph is wrongly refused.
- Fix: remove the `len(d.Parents[name]) == 0` condition.

### 5. Default readiness probe uses the wrong port (types/task.go:111)
- Expected: probe the port reachable from the host. Observed: probes `localhost:<ContainerPort>`.
- Input: `ports: "80:8080"` (container 80, host 8080). The probe dials 80 while Docker publishes 8080. The service is
  never ready and is cancelled after 20 failures, or is falsely ready if something else listens on 80.
- Evidence: `ports_probe` (trace: container 0, host 80; the same inequality holds for 80:8080).
- Fix: use `t.Ports[0].GetHostPort()`.

### 6. Output after a quiet period makes an unready service ready (task_node.go:71)
- Expected: a service that was "starting" when it stalled returns to "starting".
- Observed: the message is "starting with no output for 30s or more", but `unstall` tests `HasSuffix(..., "starting")`,
  which is never true. The phase always becomes "running".
- Schedule: service A starts; 30 s without output; A prints a line; its readiness probe has not passed. A is now
  "running": it counts as complete at run.go:294, and does not block children. If C depends on A and on job B, C starts
  when B succeeds. If A is the only requested task and has `restartPolicy: Never`, the workflow exits as completed.
- Evidence: `ready_output`, `ready_output_child`.
- Fix: `HasPrefix`, or better, store the phase from before the stall.

### 7. The quiet period alone makes an unready service ready (verified/phase/phase.go:10, run.go:294)
- Expected: a service that stalled while starting still blocks its dependents.
- Observed: "stalled" is treated like "running" for services, although `markStalled` also applies to "starting".
- Schedule: as 6, with no output at all: A stalls, B succeeds, C starts.
- Evidence: `ready_quiet_child` (output disabled, defect 6 fixed). Distinct from 6: fixing `unstall` does not help.
- Fix: do not lose the earlier phase; treat stalled-from-starting as blocked and not complete.

### 8. Readiness probe ignored when there are no ports (run.go:478-483)
- Expected: a configured readiness probe must pass before the service is ready.
- Observed: with `Ports == nil` the task is set to "running" and children are queued at once, even with a probe.
- Input: `{sh: ./server, readinessProbe: "http://localhost:8080/ready"}`, no `ports`. Children start immediately. When the probe
  passes, `queueChildren` runs again with a higher generation, so by reading, children are then cancelled and re-run.
- Evidence: `ready_noports` for the early start. The re-run is from reading, not modelled.
- Fix: test `GetReadinessProbe() != nil` instead of `Ports != nil`.

### 9. Late probe result from an abandoned run (probe.go:21-57, run.go:465-468)
- Expected: an abandoned run cannot change the state of its successor.
- Observed: the context is checked only before the request. `http.Get` has no context, and the callback does not check again.
- Schedule: run 1's probe is in flight; a file change cancels run 1; run 2 is "starting"; run 1's probe returns success. The node
  is set to "running" and children are queued, although run 2 has passed no probe. A late failure would likewise mark run 2 failed.
- Evidence: `stale`. The window is narrow: the old response must arrive after run 2 begins.
- Fix: use the context in the request, and check it atomically with the status update.

## Confirmed: further defects

### 10. A re-run can shut the workflow down (run.go:446-448 with 283-285)
- Expected: a superseded run is "cancelled". Observed: if it was waiting for a semaphore, it is set to "failed".
- Schedule: job J (default `restartPolicy: Never`) waits for a busy semaphore; a watched file changes; J's old run sets "failed" and
  sends the poison pill; the main loop reads "failed" before the new run sets "waiting", and cancels the whole workflow.
- By reading, an ordinary shutdown while a task waits for a semaphore also returns "failed tasks".
- Evidence: `slot_acqfail`. Fix: report "cancelled" if `ctx.Err() != nil`.

### 11. Child with two parents can run twice (run.go:552/556, 416; dispatch.go:16)
- Expected: one run per set of parent runs (stated purpose of `fresh`, dispatch.go:12-15).
- Observed: a parent's phase becomes "succeeded" before its `gen` increases.
- Schedule: A finishes and queues C. B sets "succeeded" but has not reached `nextGen`. The main loop handles A's event: C is unblocked
  and starts, recorded with B's old gen. B increments and queues C: C looks fresh and is cancelled and re-run, or runs again.
- Evidence: `gen`. Fix: update phase and gen in one locked step.

### 12. Liveness failure never restarts the task (run.go:456-460, 535-538)
- Expected: types/task.go:47: "it will be restarted if not" alive.
- Observed: the callback sets "failed" and cancels the run's context. The run then takes the cancelled branch: phase "cancelled",
  no restart, whatever the restart policy. By reading, overwriting "failed" can also hide the failure from the final result.
  A failed readiness probe takes the same path.
- Input: a service with `livenessProbe: "tcp://localhost:8080"` that stops listening but does not exit.
- Evidence: `live`. Fix: tell a probe failure from a supersede or shutdown, and apply the restart policy.

### 13. Integer port truncated (types/ports.go:33)
- Expected: an error, as for the string `"70000"`. Observed: `uint16(i)` wraps.
- Input: `ports: 70000` gives 4464; `ports: -1` gives 65535; `ports: 65536` gives 0.
- Evidence: `ports_int`; the string form is range-checked correctly (`ports_string`).

### 14. Probe URL port changed silently (types/probe.go:91-94)
- Expected: an error. Observed: the `ParseUint` error is dropped, and its value on overflow is 65535.
- Input: `readinessProbe: "tcp://localhost:99999"` probes 65535. The same code is at types/http_get_action.go:30.
- Evidence: `ports_url`. The model takes the `ParseUint` overflow value from its documented behaviour.

### 15. Integer port logged as 0 (run.go:321)
- Expected: `http://localhost:8080`. Observed: `ports: 8080` leaves `HostPort` 0, and the log prints `http://localhost:0`.
  The same happens for the object form without `hostPort`.
- Evidence: `ports_log`. Fix: `port.GetHostPort()`.

## Hypotheses (by reading only; not modelled)
- A cancelled run waiting for a task `mutex` (run.go:437) is not woken by cancellation. When it gets the mutex, a service without
  ports still sets "running" and queues children before it sees the cancellation.
- A job with `restartPolicy: Always` that is cancelled in the 3 s restart wait still calls `queueChildren` (run.go:553-556).
- `ports: ["80:8080", "80:8081"]`: both `Ports.Map` and `createPorts` keep only the last host port, so 8080 is not published.
- `ports: [8080]` (integers in an array) is rejected although `ports: 8080` works; this may be intended.
- `probeLoop` never closes the connection from `net.Dial` (probe.go:27), so descriptors may accumulate.
- Host processes: the group SIGKILL is sent after the grace period by a goroutine nobody waits for (proc/host.go:56-61), so kit may
  exit first and leave children that ignore SIGTERM.

## Limits
- The models abstract time, I/O, processes and the event channel's capacity; `Gen` alone models the event queue. Races are shown to be
  possible, not how likely they are.
- Kubernetes, container and web server code was read, not modelled.
- The first `Slot` model let another task's seat be held for ever, which gave a false liveness failure (including in the fixed
  variant). The model was corrected and everything re-run; the results above are from the final run.
- The tool harness saved two long command outputs outside this directory by itself; those copies were not opened.

## Commands run
All from this directory or below it.
1. `cat TASK.md && ls -laR . | head -100`
2. `cat -n` on the `internal/*.go` scheduler files, `internal/util`, `internal/verified`, `internal/types`, `internal/proc` and `internal/server.go`
   (repeated in parts with `sed -n`, `awk` because of output length)
3. `ls /opt/vb2-tools; java -version`
4. `mkdir -p models`, then here-documents to write the `.tla` files and `run.sh`
5. `bash run.sh` (twice: before and after correcting `Slot.tla`), which ran, for each check `<n>` with module `<M>`:
   `java -Djava.io.tmpdir="$PWD/out" -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -metadir "$PWD/out/meta-<n>" -config cfg/<n>.cfg <M>.tla > out/<n>.txt 2>&1`
   and used `mkdir`, `tr`, `grep`, `head`, `tail`, and `rm -rf out/meta-*`. The checks, in order:
   - `sup_newest` (`Supersede`)
   - `sup_live` (`Supersede`)
   - `sup_order` (`Supersede`)
   - `sup_fixed` (`Supersede`)
   - `slot_cancel` (`Slot`)
   - `slot_cancel_live` (`Slot`)
   - `slot_log` (`Slot`)
   - `slot_acqfail` (`Slot`)
   - `slot_fixed` (`Slot`)
   - `slot_fixed_log` (`Slot`)
   - `cycle` (`Cycle`)
   - `cycle_hang` (`Cycle`)
   - `cycle_noalarm` (`Cycle`)
   - `cycle_fixed` (`Cycle`)
   - `ready_output` (`Ready`)
   - `ready_output_child` (`Ready`)
   - `ready_quiet_child` (`Ready`)
   - `ready_noports` (`Ready`)
   - `ready_fixed` (`Ready`)
   - `ready_fixed_noports` (`Ready`)
   - `stale` (`StaleProbe`)
   - `stale_fixed` (`StaleProbe`)
   - `gen` (`Gen`)
   - `gen_fixed` (`Gen`)
   - `live` (`Live`)
   - `live_fixed` (`Live`)
   - `ports_probe` (`Ports`)
   - `ports_log` (`Ports`)
   - `ports_int` (`Ports`)
   - `ports_url` (`Ports`)
   - `ports_string` (`Ports`)
   - `ports_fixed` (`Ports`)
6. `grep`, `sed -n`, `ls`, `sed -i` on `models/out` and `models/run.sh` to read traces and adjust the summary line
7. `python3 -` with an inline script to correct `Slot.tla` and the summary line of `run.sh`
8. `cat > REPORT.md`, with `sed`, `grep` and `awk` to list the checks, then `tail` and `wc` to check the file
