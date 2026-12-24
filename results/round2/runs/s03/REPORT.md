# Audit: scheduler and port parsing (TLA+ / TLC)

**Result: 14 defects confirmed in TLC models (C1-C14), 2 confirmed behaviours whose intent is unclear (B1-B2), and 9 unmodelled hypotheses.**

"Confirmed" means that TLC found a counterexample in a hand-written model of the cited lines, and that
I compared the trace with the source. No Go code was run, so nothing here was reproduced on the real binary.
The models are in `tla/`. `tla/run.sh` runs every configuration, and full traces are in `tla/out/<config>.txt`.
Each model has a `Fix...` switch. For C1-C14 the same property passes with the fix on, which ties the
violation to the cited line. The bounds are small (2 parents and 1 child, or 1 task with at most 3 runs).

Main-loop handling of one event is atomic in the models. That is one of the real schedules, so it does not
invent counterexamples, but the passing "fixed" runs do not prove the absence of finer races.

## Confirmed findings

### Scheduler

**C1. Only the last dependency decides whether a task is blocked** - `internal/run.go:351` (high)
- Expected: a task starts only when all its parents allow it (comment at line 347).
- Observed: `blocked = parent.blocked()` overwrites the previous result, so the last parent wins.
- Schedule: `c` has `dependencies: [a, b]`. `b` succeeds while `a` is still pending, running or failed. `b` queues `c`, and `c` starts.
- Evidence: `d1_lastparent` violates `NoEarlyStart` (7 states); `d1_fixed` passes.
- Fix: `blocked = blocked || parent.blocked()`.

**C2. A probe failure is treated as a deliberate cancel: no restart, and the failure is lost** - `internal/run.go:466-486`, `546-549`, `500-508` (high)
- Expected: a task that fails its liveness probe "will be restarted" (`types/task.go:47`). With `restartPolicy: Never`, kit exits with an error.
- Observed: the callback sets `failed` and calls `cancel()`. `Run` then returns, line 546 sees a cancelled context, overwrites the phase with `cancelled` and returns before the hook and the restart.
- Schedules:
  - Policy Always (the service default): the probe fails, the phase becomes `cancelled`, and the service stays down. `l2_probe_always`.
  - Policy Always: the process crashes, and the probe reaches its threshold during the 3 s restart delay. `cancel()` makes `restart()` take `ctx.Done()`, so there is no restart. `l2_crash_then_probe`.
  - Policy Never: `cancelled` is written before the main loop reads the pill, so kit never exits. `l2_never_hang`.
  - Policy Never: the main loop sees `failed` and shuts down, but the phase is `cancelled` when failures are collected (line 253). Kit returns nil, as if it had succeeded. `l2_never_result`.
- Evidence: the four configurations above are violated; `l2_fixed`, `l2_never_fixed` and `l2_never_fixed2` pass.
- Fix: record that the probe caused the cancel, and send that case down the failure/restart path.

**C3. `restartPolicy: OnFailure` never restarts, and kit hangs** - `internal/run.go:560` (also 288) (high)
- Expected: `OnFailure` is a documented policy (`types/task.go:85`), so a failed task restarts.
- Observed: only `"Always"` restarts, and only `"Never"` makes kit exit on failure. An `OnFailure` task gets neither.
- Input: a job with `sh: exit 1` and `restartPolicy: OnFailure`. It stays `failed` and kit waits for ever.
- Evidence: `l1_onfailure` violates `RestartsAfterFailure` (ends in stuttering with an empty queue); `l1_fixed` passes.

**C4. A run cancelled while it waits for a semaphore is marked `failed`** - `internal/run.go:456-459` (medium-high)
- Expected: a cancelled run is not a failure (compare lines 545-549).
- Observed: `Acquire` returns the context error and the phase becomes `failed`.
- Schedules, with a job (policy Never) waiting for a full semaphore:
  - Ctrl-C: kit returns `failed tasks: [...]` and runs the graph `onFailure` hook. `l3_sem_intr`.
  - A watched file changes: the old run writes `failed`, the main loop reads its pill before the new run writes `waiting`, and the whole workflow exits. `l3_sem_watch`.
- Evidence: both are violated; `l3_fixed_intr` and `l3_fixed_watch` pass.

**C5. A child can still run twice for one completion of each parent** - `internal/run.go:554-566`, `425-426`, `361-369`; `internal/dispatch.go:16` (medium-high)
- Expected: `fresh` stops the second run (comment at `dispatch.go:12-15`).
- Observed: the phase becomes `succeeded` before `nextGen()` increments the gen. The `onSuccess` hook runs between them, so the window can be long.
- Schedule: `a` finishes and queues `c`. `b` sets `succeeded` but has not reached `nextGen`. The main loop starts `c` and records `{a:1, b:0}`. `b` then increments its gen and queues `c`. 1 > 0 is "fresh", so `c` is cancelled and started again.
- Evidence: `d2_genrace` (with C1 fixed) violates `NoDuplicate` (11 states); `d2_fixed` passes.
- Fix: change the phase and the gen under one lock.

**C6. A service that stalls while starting counts as ready** - `internal/verified/phase/phase.go:10`, `internal/task_node.go:56-61`, `internal/run.go:299-302` (medium)
- Expected: a `starting` service blocks its children until its readiness probe passes.
- Observed: `starting` becomes `stalled` after 30 s without output, and `stalled` does not block for a service. The completion check also counts it as complete.
- Schedule: `c` depends on service `a` (with ports) and job `b`. `a` is silent for 30 s and not ready (the default probe allows about 100 s). `b` succeeds, and `c` starts.
- Evidence: `d3_stalled` (with C1 fixed) violates `NoEarlyStart`; `d3_fixed` passes.

**C7. The readiness probe is ignored for a service without ports** - `internal/run.go:488-494` (medium-high)
- Expected: a service with a `readinessProbe` becomes `running` only when the probe passes.
- Observed: the code tests `t.Ports != nil`, not whether a probe exists. The service is `running` and queues its children at once. When the probe passes, it queues them again with a new gen, so they are cancelled and restarted.
- Input: service `a` with `readinessProbe: http://localhost:8080/ready` and no `ports`, and a child of `a`.
- Evidence: `d4_probeonly` violates `NoEarlyStart` and `d4_probeonly_dup` violates `NoDuplicate`; `d4_fixed` and `d4_fixed_dup` pass.

**C8. An `Always` job restarts before it queues its children, so they can be dropped** - `internal/run.go:560-566` (medium)
- Expected: a job that succeeds starts its children.
- Observed: `restart()` waits 3 s and queues the job itself, and only then does `queueChildren()` run. Children are always at least 3 s late. The new run can set `waiting` before the main loop reads the child event, which is then dropped as blocked. The same race recurs on each cycle.
- Evidence: `r1_order` violates `ChildNotDropped` and `r1_order2` violates `ChildBeforeRestart`; `r1_fixed` and `r1_fixed2` pass.
- Fix: call `queueChildren()` before `restart()`.

**C9. Probe failures accumulate and are not consecutive** - `internal/probe.go:45-50` (medium-high)
- Expected: `failureThreshold` is the "minimum consecutive failures" (`types/probe.go:23`).
- Observed: a success never resets `failures`. A long-lived healthy service is stopped after enough isolated failures (20 by default). C2 then keeps it down.
- Input: threshold 3, outcomes fail, ok, fail, fail. The failure callback runs after 2 consecutive failures.
- Evidence: `p1_consecutive` violates `FailOnlyConsecutive`; `p1_fixed` passes.

**C10. A probe in flight from a cancelled run changes the state of the new run** - `internal/probe.go:21-56`, `internal/run.go:476-483` (low-medium, narrow race)
- Expected: callbacks of a cancelled run have no effect.
- Observed: the context is checked only before the dial. A callback that arrives late sets `running` and queues children while the new instance is still `starting`. A late failure similarly writes `failed`.
- Schedule: the probe connects, a watched file changes, run 1 ends, run 2 sets `starting`, and then the callback of run 1 sets `running`.
- Evidence: `p3_stale` violates `RunningMeansReady` (7 states); `p3_fixed` passes. The fix needs the context check and the status write to be one step.

**C11. A task is skipped although one target is out of date** - `internal/types/task.go:189-201`, used at `internal/run.go:437` (medium)
- Expected: skip only if all targets are newer than the newest source (comment at line 171).
- Observed: the code compares the newest target, not the oldest.
- Input: source mtime 1, targets with mtimes 1 and 2. The task is skipped. (A target older than the source gives the same result.)
- Evidence: `skip` violates `SkipOnlyIfAllNewer`; `skip_fixed` passes.

### Port parsing

**C12. `host:container` strings are parsed the wrong way round** - `internal/types/port.go:44-55` (high)
- Expected: `Unstring` reverses `String`, which writes `host:container` (line 66), the usual Docker order.
- Observed: the first number becomes the container port and the second the host port.
- Input: `"8080:80"` gives container 8080 and host 80. TLC's instance is container 80, host 443: it is written as `443:80` and read back as container 443, host 80. The default readiness probe then uses the wrong port too.
- Evidence: `port_RoundTrip` violated; `port_RoundTrip_fixed` passes.

**C13. Out-of-range port numbers are accepted silently** - `internal/types/ports.go:31-34`, `internal/types/probe.go:91-93`, `internal/types/http_get_action.go:30` (medium)
- Expected: an error, as `Port.Unstring` gives.
- Observed: a bare number is truncated by `uint16(i)`: `ports: 70000` gives 4464, `-1` gives 65535. In a probe URL the `ParseUint` error is discarded, and `ParseUint` returns its maximum on a range error: `tcp://localhost:70000` probes port 65535.
- Evidence: `port_IntRejectsOutOfRange` and `port_ProbeRejectsOutOfRange` violated; both `_fixed` runs pass. `http_get_action.go:30` has the same code but was found by reading.

**C14. The "running" list prints `http://localhost:0`** - `internal/run.go:327` (low)
- Expected: the effective host port.
- Observed: the code prints the raw `HostPort`, which is 0 for `ports: 8080` and for `{containerPort: 8080}`. `GetHostPort()` handles this default.
- Evidence: `port_PrintedPortIsHostPort` violated; the `_fixed` run passes.

## Confirmed behaviour, intent unclear

**B1. Kit exits as soon as a service with `restartPolicy: Never` (or `OnFailure`) is ready** - `internal/run.go:299-318`.
A `running` service counts as complete, and it is removed from `pendingTasks` unless its policy is `Always`. If it is the only
requested task, kit cancels it once it is ready. The comment at line 276 speaks only of succeeded or skipped jobs,
but the comment at line 300 calls a running service complete. Evidence: `l4_svc_never` violated; `l4_fixed` passes.

**B2. One failed probe followed by a success restarts all children** - `internal/probe.go:45-53`, `internal/run.go:476-479`.
`successes` returns to 0 and reaches the threshold again, so `readyFunc(true)` runs again, the gen increases and the children
are re-run, although the service never became unready. Sequence: ok, fail, ok. Evidence: `p2_flap` violates `ReadyOncePerRun`.
I did not model a fix. Re-running children could be meant for a real recovery, but not obviously for a failure below the threshold.

## Hypotheses (from reading only, not modelled)

- H1. `proc/host.go:35`: `exec.CommandContext` sends SIGKILL to the leader as soon as the context is cancelled, in a race with the SIGTERM at line 71. The grace period would then not apply to the main process.
- H2. `proc/container.go:190-195`: the stop goroutine of an old run finds the container by name. After a restart it could stop the container that the new run has just started.
- H3. `types/ports.go:59-65` and `proc/container.go:233`: two host ports for one container port (`8080:80 8081:80`) keep only the last.
- H4. `types/port.go:31`: a list of numbers (`ports: [8080]`) is rejected, although `ports: 8080` works.
- H5. `probe.go:27,30`: the TCP connection is never closed explicitly, and HTTP probes have no timeout or context, so an endpoint that hangs is never counted as a failure.
- H6. `run.go:447`: the mutex wait ignores cancellation. A cancelled service without ports can then still set `running` and queue its children.
- H7. `run.go:510-514`: if the log file cannot be created, an `Always` task is neither restarted nor makes kit exit.
- H8. `run.go:307`: a skipped task with policy `Always` (the service default) stays in `pendingTasks`, so kit does not exit when everything is skipped.
- H9. `types/port.go:42-60`: port 0 is accepted.

## Coverage and limits

- Read but found no defect in: `dag.go` (cycle check, subgraph), `verified/hook`, `verified/envvar`, and the draining of `events` at shutdown.
- Modelled only through the findings above: event channel capacity, more than two parents, and real time were not modelled.
- `server.go`, `terminal.go` and `proc/kubernetes.go` were only skimmed, as they are outside the stated scope.
- No production file was changed. The only additions are `tla/` and this report.
- TLC itself unpacked its standard modules (for example `Naturals.tla`) into `/tmp`. The first two large listings were truncated by my tool, which saved the full copies outside this directory; I did not open those copies and listed the files again instead.

## Commands run

All in this directory or its `internal/` and `tla/` subdirectories.

1. `cat TASK.md`; `ls -laR . | head -100`
2. `date`; `cat -n run.go`; `ls -la /opt/vb2-tools`; `java -version`
3. `for f in ...; do echo ...; cat -n $f; done` over `dag.go dispatch.go task_node.go probe.go util/*.go verified/*/*.go`, the `types/*.go` files, `proc/*.go`, `log_writer.go func_writer.go server.go terminal.go` (run twice, in smaller groups the second time; once with `| tail -n +60`)
4. `grep -nE '^(go|toolchain) ' go.mod`; `mkdir -p tla`; `cat > tla/<file>` for the seven `.tla` modules and `run.sh`; `chmod +x run.sh`
5. `./run.sh` (first run: Lifecycle and RestartOrder did not parse, and two port checks stopped on a type error in my model)
6. `grep -vE ... out/{l1_fixed,r1_order}.txt | head -25`; `sed -i` on `Ports.tla`, `Lifecycle.tla` and `RestartOrder.tla` to correct those model errors
7. `./run.sh | grep -E '^(l|r|port)'` (final results for these; the other configurations gave results in both runs from unchanged models); `grep -A8 -iE 'parse error|Semantic errors' out/{l1_fixed,r1_order}.txt`
8. `ls`; an inline `python3 -I -` script that printed selected variables from the traces in `out/`; `grep -A4 'violated by the initial' out/<config>.txt`; `date`
9. `rm -rf tla/states`; `find . -newer TASK.md -type f -not -path './tla/*'` (check for changed production files); `cat > REPORT.md`; the final check in item 10
10. `grep ... run.sh | awk ...` (generated the list below); `tail -45 REPORT.md`; `sed -i` on REPORT.md (this line); `grep -lE 'No error has been found' tla/out/*.txt | wc -l`; `grep -LE 'No error has been found' tla/out/*.txt | wc -l`; `ls tla/out | wc -l`; `ls -l REPORT.md`

`run.sh` runs this once per configuration (constants in `tla/cfg/<config>.cfg`):

    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d1_lastparent -config cfg/d1_lastparent.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d1_fixed -config cfg/d1_fixed.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d2_genrace -config cfg/d2_genrace.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d2_fixed -config cfg/d2_fixed.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d3_stalled -config cfg/d3_stalled.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d3_fixed -config cfg/d3_fixed.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d4_probeonly -config cfg/d4_probeonly.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d4_probeonly_dup -config cfg/d4_probeonly_dup.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d4_fixed -config cfg/d4_fixed.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/d4_fixed_dup -config cfg/d4_fixed_dup.cfg Dispatch.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l1_onfailure -config cfg/l1_onfailure.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l1_fixed -config cfg/l1_fixed.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l2_probe_always -config cfg/l2_probe_always.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l2_fixed -config cfg/l2_fixed.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l2_crash_then_probe -config cfg/l2_crash_then_probe.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l2_never_hang -config cfg/l2_never_hang.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l2_never_result -config cfg/l2_never_result.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l2_never_fixed -config cfg/l2_never_fixed.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l2_never_fixed2 -config cfg/l2_never_fixed2.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l3_sem_intr -config cfg/l3_sem_intr.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l3_sem_watch -config cfg/l3_sem_watch.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l3_fixed_intr -config cfg/l3_fixed_intr.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l3_fixed_watch -config cfg/l3_fixed_watch.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l4_svc_never -config cfg/l4_svc_never.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/l4_fixed -config cfg/l4_fixed.cfg Lifecycle.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/r1_order -config cfg/r1_order.cfg RestartOrder.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/r1_order2 -config cfg/r1_order2.cfg RestartOrder.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/r1_fixed -config cfg/r1_fixed.cfg RestartOrder.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/r1_fixed2 -config cfg/r1_fixed2.cfg RestartOrder.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/p1_consecutive -config cfg/p1_consecutive.cfg Probe.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/p1_fixed -config cfg/p1_fixed.cfg Probe.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/p2_flap -config cfg/p2_flap.cfg Probe.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/p3_stale -config cfg/p3_stale.cfg StaleProbe.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/p3_fixed -config cfg/p3_fixed.cfg StaleProbe.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/skip -config cfg/skip.cfg Skip.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/skip_fixed -config cfg/skip_fixed.cfg Skip.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/port_RoundTrip -config cfg/port_RoundTrip.cfg Ports.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/port_RoundTrip_fixed -config cfg/port_RoundTrip_fixed.cfg Ports.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/port_IntRejectsOutOfRange -config cfg/port_IntRejectsOutOfRange.cfg Ports.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/port_IntRejectsOutOfRange_fixed -config cfg/port_IntRejectsOutOfRange_fixed.cfg Ports.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/port_ProbeRejectsOutOfRange -config cfg/port_ProbeRejectsOutOfRange.cfg Ports.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/port_ProbeRejectsOutOfRange_fixed -config cfg/port_ProbeRejectsOutOfRange_fixed.cfg Ports.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/port_PrintedPortIsHostPort -config cfg/port_PrintedPortIsHostPort.cfg Ports.tla
    java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/port_PrintedPortIsHostPort_fixed -config cfg/port_PrintedPortIsHostPort_fixed.cfg Ports.tla
