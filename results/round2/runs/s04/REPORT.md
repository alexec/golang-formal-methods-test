# Audit: scheduler and port parsing (TLA+ / TLC)

**Result: 18 findings confirmed in the models (12 scheduler, 6 port parsing), and 6 unmodelled hypotheses.**
No Go was run and no production file was changed. "Confirmed" means that TLC found the bad state in a
hand-written model of the code, and I matched the trace to the source. It does not mean that it was reproduced in Go.

## Method

- `tla/Sched.tla` models the main loop, task goroutine, probe goroutine, stall timer, bounded `events` channel,
  `node.mu`, semaphore and parent generations. Each status write, send and lock is a separate step.
- `tla/Ports.tla` models the parsers on boundary values. `tla/Dag.tla` transcribes `findCycle` and checks all 512 graphs on 3 nodes.
- Every violated property has a control: the same model with that defect repaired (`Fix`) passes exhaustively within
  its bounds. The repairs are model controls, not tested patches.
- Logs are in `tla/out/<model>.log`. Rerun everything with `tla/run.sh`; `tla/trace.py` prints compact traces.
- Paths below are relative to `internal/`.

## Confirmed: scheduler

### S1. A cycle that no root reaches is accepted, and the workflow hangs (high)
- **Where:** `dag.go:69`. The DFS starts only from nodes with no parents.
- **Input:** tasks `a` (dependencies: b) and `b` (dependencies: a), or a task that depends on itself.
- **Expected:** `dependency cycle detected`.
- **Observed:** `findCycle` returns nil. If every selected task has a parent, `run.go:92-96` sends no initial event, so the main loop waits until interrupted.
- **Evidence:** `Dag_FALSE` (smallest: `E = {<<c,c>>}`) and `Dag_Start`. `Dag_TRUE`, which starts from every node, passes on all 512 graphs.

### S2. A cancelled task never releases its semaphore (high)
- **Where:** `run.go:535-538` returns before the `Release` at 540-542. By inspection, the log-file error return at 500-503 leaks too.
- **Schedule:** semaphore size 1. Task `a` acquires it and runs, a watched file changes, and the run is cancelled.
- **Expected:** the seat is returned and the new run starts.
- **Observed:** the seat is lost. The rerun waits at line 446 for ever, as does any other task that uses this semaphore.
- **Evidence:** `MC_SemLeak` violates `NoSemLeak`; `MC_SemLeakFixed` passes.

### S3. Cancelling a task that waits for a semaphore counts as a failure and stops the workflow (high)
- **Where:** `run.go:446-448`, then `run.go:283-285`.
- **Schedule:** job `a` waits for a semaphore (restart policy defaults to `Never`). A watched file of `a` changes, and `doCancel` makes `Acquire` return `context.Canceled`.
- **Expected:** phase `cancelled`, then the rerun proceeds.
- **Observed:** phase `failed`. The main loop can read it before the rerun changes it, and then cancels the whole workflow although nothing failed. By inspection, an interrupt during the wait also returns `failed tasks: [...]`.
- **Evidence:** `MC_SemFail` violates `OnlyRealFailureExits`; `MC_SemFailFixed` and `MC_SemFailNoWatch` pass.

### S4. A child with two parents can run twice (high)
- **Where:** the phase is published at `run.go:552` (also 428, 467, 481), but `gen` is incremented later at `run.go:416`. `dispatch.go:16-26` relies on `gen`.
- **Schedule:** `c` depends on `a` and `b`.
  1. `a` succeeds and queues `c`.
  2. `b` sets `succeeded` but has not reached `nextGen()`.
  3. The main loop sees both parents unblocked, records gens `a=1, b=0` and starts `c`.
  4. `b` increments to 1 and queues `c`. The check says fresh, so `c` is cancelled and run again.
- **Expected:** one run, which is the stated purpose of `fresh`.
- **Observed:** two runs with no file change or restart. The first can be killed midway.
- **Evidence:** `MC_DoubleRun` violates `OneExec`; `MC_DoubleRunFixed` (phase and gen change in one step) passes.

### S5. A failed liveness or readiness probe stops the task and never restarts it (high)
- **Where:** `run.go:456-461` and `469-472` call `cancel()`; `run.go:535-538` then returns as a normal cancellation, before `restart()`.
- **Schedule:** a service with the default policy `Always` reaches its probe's failure threshold.
- **Expected:** a restart. `types/task.go:47` says "it will be restarted if not".
- **Observed:** `failed` is overwritten by `cancelled`, no restart is queued, and the workflow idles with the service down.
- **Evidence:** `MC_ProbeRestart` violates `AlwaysRestarted`; `MC_ProbeRestartFixed` passes.

### S6. Output from a stalled, still-starting service marks it `running` (medium)
- **Where:** `task_node.go:71` tests `HasSuffix(Message, "starting")`, but `markStalled` (line 59) writes `"starting with no output for ..."`. It should test the prefix.
- **Schedule:** a service with ports is silent for the stall timeout (30 s by default) while `starting`, then prints a line.
- **Expected:** back to `starting`.
- **Observed:** `running` before the readiness probe has passed. Children queued by another parent are unblocked, and the main loop counts the service as up.
- **Evidence:** `MC_Unstall` violates `RunningMeansReady`; `MC_UnstallFixed` passes.

### S7. A service that stalls while starting is treated as ready (medium)
- **Where:** `verified/phase/phase.go:10-11` and `run.go:294-297`. `stalled` does not say whether the task was `starting` or `running`.
- **Schedule:** `c` depends on service `s` and job `j`. `s` is silent while `starting` and becomes `stalled`; `j` finishes and queues `c`.
- **Expected:** `c` waits until `s` is ready.
- **Observed:** `Blocked("stalled", false)` is false, so `c` starts. No output is needed, so this is separate from S6.
- **Evidence:** `MC_StallBlockedIso` (S4 and S6 repaired) violates `ParentsReady`. `MC_StallBlockedNoStall` and `MC_StallBlockedFixed` pass.

### S8. A job with `restartPolicy: Always` queues its children late, and can block them (medium)
- **Where:** `run.go:553-556`. `restart()` runs before `queueChildren()`.
- **Schedule:** job `s` (`Always`) succeeds; `c` depends on it. `restart()` waits 3 s and queues `s`, and only then is `c` queued. The new run of `s` can set `waiting` before the main loop handles `c`.
- **Expected:** `c` is queued as soon as `s` succeeds.
- **Observed:** `c` is always delayed by 3 s. In the losing order it is discarded as blocked, and the same race repeats in each cycle.
- **Evidence:** `MC_RestartOrder` and `MC_RestartOrderIso` (S4 repaired) violate `NoLostChild`; `MC_RestartOrderFixed` passes.

### S9. The readiness probe is ignored when a service has no `ports` (high)
- **Where:** `run.go:478-483`. Only `t.Ports != nil` is checked.
- **Input:** a service with `readinessProbe: http://localhost:8080/ready`, no `ports`, and a dependent task.
- **Expected:** `starting` until the probe succeeds.
- **Observed:** `running` ("no ports to expose") and children queued at once. When the probe later succeeds, line 468 queues them again with a new gen, so they are restarted (second part by inspection).
- **Evidence:** `MC_ProbeNoPorts` violates `ParentsReady`; `MC_ProbeNoPortsFixed` passes.

### S10. One transient probe failure restarts all children (medium)
- **Where:** `probe.go:45-54` with `run.go:465-468`. One failure resets `successes`, so the next success equals the threshold again.
- **Schedule:** a ready service with `successThreshold` 1 gives probe results ok, fail, ok. The failure threshold (default 20) is never reached.
- **Expected:** no transition. `types/probe.go:21` describes success "after having failed".
- **Observed:** `queueChildren()` runs again, gen increases, and running children are cancelled and rerun.
- **Evidence:** `MC_Flap` violates `OneExec`; `MC_FlapNoFlap` and `MC_FlapFixed` pass.

### S11. A probe callback from a cancelled run overwrites the task's phase (low, narrow race)
- **Where:** `probe.go:22-54`. The context is checked before the dial but not before the callback.
- **Schedule:** a dial succeeds, a file change cancels the run, the run sets `cancelled`, and then the old callback runs.
- **Expected:** the result is discarded.
- **Observed:** the phase becomes `running` with no ready process, and children are queued.
- **Evidence:** `MC_StaleProbe` violates `RunningMeansReady`; `MC_StaleProbeFixed` passes.

### S12. A superseded run that is still pending is not cancelled (low)
- **Where:** `run.go:368` cancels only the function stored at `run.go:381`, which is set after `node.mu` is acquired.
- **Schedule:** a second event for job `a` arrives before the first run's goroutine has stored its cancel function, for example while it waits for the previous process to stop.
- **Expected:** only the newest run executes.
- **Observed:** the superseded run executes too, so jobs repeat work. For a service, the newer run stays queued behind it. The surviving process did start after both events, so it does not use stale input.
- **Evidence:** `MC_PendingRun` violates `NoStaleExec`; `MC_PendingRunFixed` passes.

## Confirmed: port parsing

The control for P1-P6 is `Ports_Fixed`, which passes on all 86 inputs. `Ports_StrExact` passes on the unmodified
model: string ports outside 0-65535 are correctly rejected. The control for P6 is trivial (the check is switched off), so P6 rests on its violation and the source.

### P1. Integer ports outside 0-65535 wrap silently (high)
- **Where:** `types/ports.go:33`, `uint16(i)`.
- **Input:** `ports: 70000`, `ports: -1`, `ports: 65536`.
- **Expected:** an error, as for the string `"70000"`.
- **Observed:** ports 4464, 65535 and 0.
- **Evidence:** `Ports_IntRange` (trace: -1 gives 65535; the other values follow from the same modulo rule).

### P2. The default readiness probe uses the container port, not the host port (high)
- **Where:** `types/task.go:111`. The probe dials `localhost` on the host (`probe.go:27`), but Docker and the Kubernetes forwarder expose `GetHostPort()`.
- **Input:** a container task with `ports: "80:8080"`.
- **Expected:** probe `localhost:8080`.
- **Observed:** probe `localhost:80`. The service never becomes ready and is cancelled at the failure threshold (then S5 applies), or another process on port 80 makes it look ready.
- **Evidence:** `Ports_ProbeHost`.

### P3. `ports: null` creates a port 0 (medium)
- **Where:** `types/ports.go:31-34`. `encoding/json` calls `UnmarshalJSON` with `null`, and decoding `null` into an int succeeds and leaves 0.
- **Input:** YAML `ports:` with no value.
- **Expected:** no ports.
- **Observed:** `[{0 0}]`. The task becomes a service (`task.go:206`) and gets a probe on port 0.
- **Evidence:** `Ports_NullIsEmpty`. The `encoding/json` behaviour is a modelled assumption from its documented rules.

### P4. The running-tasks list prints port 0 (low)
- **Where:** `run.go:321` uses `port.HostPort` instead of `GetHostPort()`. `types/ports.go:13` (`Less`) has the same mistake, by inspection.
- **Input:** `ports: 8080` or `ports: [{containerPort: 8080}]`.
- **Expected:** `http://localhost:8080`.
- **Observed:** `http://localhost:0`.
- **Evidence:** `Ports_LogPort`.

### P5. Two host ports for one container port: only the last is kept (low)
- **Where:** `types/ports.go:62`, and `proc/container.go:233`, which assigns instead of appending.
- **Input:** `ports: "8080:9090 8080:9091"`.
- **Expected:** both host ports, or an error.
- **Observed:** 9090 is dropped silently.
- **Evidence:** `Ports_AllBound`.

### P6. Probe URLs with an invalid port are accepted (medium)
- **Where:** `types/probe.go:92` and `types/http_get_action.go:30` discard the `ParseUint` error.
- **Input:** `readinessProbe: tcp://localhost:70000`.
- **Expected:** an error.
- **Observed:** `ParseUint` returns the maximum on overflow, so port 65535 is probed.
- **Evidence:** `Ports_ProbeUrl`.

## Confirmed behaviour, but the intent is unclear (not counted above)

- **I1. A service whose policy is not `Always` ends the workflow as soon as it runs.** `run.go:294-303`. Input: one requested service
  with `restartPolicy: Never`. The log says "all requested tasks completed", and the running service is cancelled.
  Evidence: `MC_SvcNever` violates `CompletedMeansDone`; `MC_SvcNeverFixed` passes. This may be a deliberate way to stop once a service is ready.
- **I2. `ports: [8080]` is rejected although `ports: 8080` is accepted.** `types/port.go:31-34` decodes a number into a string.
  Evidence: `Ports_ListInt`. This may be an intended format limit.

## Hypotheses (by reading only, not modelled)

- **H1.** `proc/host.go:35`: `exec.CommandContext` sends SIGKILL to the main process on cancel, so it probably does not get the configured grace period.
- **H2.** `run.go:489-497`: if a probe reaches its failure threshold during the 3 s restart delay, its `cancel()` probably prevents the restart.
- **H3.** `probe.go:27`: successful TCP probe connections are never closed, so descriptors may accumulate until garbage collection.
- **H4.** `server.go:72-77`: with more than 100 tasks, `/events` fills its 100-slot channel before anything reads it, and the handler blocks.
- **H5.** `run.go:158-175`: only Write and Create are handled. An editor that saves by rename may stop triggering reruns for a directly watched file.
- **H6.** `types/probe.go:84-87`: `period=500ms` truncates to 0, which means the 5 s default.

## Limits

- The scenarios are small: 1-3 tasks, at most 4 runs, and at most 2 file changes. A passing control says nothing beyond those bounds.
- Time is abstract. TLC shows that an order is possible, not how likely it is.
- The models do not cover mutex tasks, `Skip()`, the file watcher internals, the UI server, or Docker and Kubernetes behaviour.

## Commands run

All were run in this directory or below it. Python was used only to generate configurations and format traces.

1. `cat TASK.md`; `ls -laR . | head -80`
2. `date`; `cat -n` on `run.go`, `dag.go`, `task_node.go`, `dispatch.go`
3. `cat -n` / `sed -n` on `types/*.go` (port, ports, task, tasks, strings, spec, workflow, probe, env*, tcp*, http*), `probe.go`, `util/*.go`, `proc/{proc,host,noop,container,kubernetes}.go`, `server.go`, `log_writer.go`; `find verified -type f` with `tail` / `cat -n`. The first attempt was truncated, so the files were read again in smaller parts.
4. `grep -n -i "port" proc/kubernetes.go`; `java -version`; `ls /opt/vb2-tools`
5. `grep -n "^go \|yaml\|x/sync" go.mod`; `mkdir -p tla`; heredocs (`cat`) to write the files in `tla/`; `ls`; `rm MC_*` (my own first generated files)
6. `python3 gen.py` (twice); `printf` to write `Ports_*.cfg` and `Dag_*.cfg`; `chmod +x run.sh`
7. `timeout 580 ./run.sh`, then `./run.sh <models>` four times. Each model runs
   `timeout 150 java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 4 -metadir out/states/<name> -config <cfg>.cfg <module>.tla`.
   The first three rounds had parse or layout errors in `Sched.tla`, which I fixed with `sed -i`; the logs kept are from the later clean runs.
8. `grep` on `Sched.tla` and `out/*.log`; `python3 - <<E` to edit `gen.py`; `python3 trace.py out/MC_*.log`
9. `rm -rf tla/out/states`; `cat` to write this report; the final check in item 10
10. `grep -n` for cited lines; `grep -L` / `grep -l` on `tla/out/*.log` for outcomes; `sed -i` on this report; `ls`
