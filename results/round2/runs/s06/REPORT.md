# Audit: scheduler and port parsing (TLA+ / TLC)

**Result: 17 confirmed defects** (10 scheduler, 2 probe/skip decision, 5 port parsing), plus 9 unconfirmed or intent-dependent items.

"Confirmed" means that TLC found a counterexample in a hand-written model of the cited lines, and that I checked each step of it against the source. No Go code was run, so nothing here was reproduced in the real program. No production file was changed.

## Method and limits

- `tla/Sched.tla` models `RunSubgraph`: the FIFO event queue, the main loop, the run goroutines, cancel, the node lock, one semaphore with one seat, gens, probes, stall timers, watch events, interrupt and shutdown.
- `tla/Small.tla` models the sequential functions over small domains.
- Each scheduler scenario (S1-S10) runs as written (`*Bug`, violated) and with only that defect repaired in the model (`*Fixed`, no violation). S2 has S1 repaired in both, so it is a separate defect. P1, P2, P4, D1, D2 and S10 have the same control in `SmallFixed.tla`. P3 and P5 have none.
- Bounds: 1-3 tasks, at most 2 runs per task, at most one watch, stall or interrupt event. "No violation" holds only within these bounds.
- Simplifications: a phase write and its poison pill are one step, and hook bodies are not modelled. Named mutexes, event-channel capacity, the UI, containers, Kubernetes and OS processes are not modelled either.

## Confirmed: scheduler

### S1. A blocked parent is ignored if a later parent is not blocked - `internal/run.go:349-355`
- Cause: `blocked = parent.blocked()` overwrites the value on each iteration, so only the last parent counts.
- Expected: a task starts only when all its parents allow it (comment at line 347).
- Observed: `C` with `dependencies: [A, B]` starts while `A` is pending or running. It would also start after `A` failed with a policy other than `Never`.
- Schedule: A and B are dispatched; B succeeds and queues C; the loop reads A (blocked), then B (not blocked); C starts.
- Evidence: `BlkBug.out`, `NoBlockedStart` violated, 12 states. Repair: `blocked = blocked || parent.blocked()`.

### S2. A child with two parents can run twice - `internal/run.go:554-566`, `425-426`; `internal/dispatch.go:16`
- Cause: a parent's phase becomes `succeeded` at line 554, but its gen increases only at line 426, after the onSuccess hook. In this window the parent is unblocked with its old gen.
- Expected: one run per set of parent runs (the stated purpose of `dispatches.fresh`).
- Observed: C starts, is cancelled and starts again. A slow `onSuccess` hook on B makes the window wide. Side effects of C can happen twice.
- Schedule: A succeeds and queues C; B sets `succeeded` (gen still 0); the loop starts C with gens {A:1, B:0}; B increases its gen to 1 and queues C; `fresh` is true; C is cancelled and restarted.
- Evidence: `GenBug.out`, `SingleRun` violated, 21 states. Repair: change phase and gen in one locked step.

### S3. A service that stalls while starting counts as ready - `internal/verified/phase/phase.go:10`, `internal/task_node.go:53-62`, `internal/run.go:299-302`
- Cause: `markStalled` changes `starting` to `stalled`, and both `Blocked` and the completion check treat `stalled` as `running`.
- Expected: a service that is not ready still blocks its children.
- Observed: the child starts. By the same rule (read from the code, not a separate TLC property), the main loop also counts the service as complete.
- Schedule: C depends on job A and service B (with ports). B prints nothing for 30 s and its probe has not passed, so it is `stalled`; A succeeds and queues C; C starts.
- Evidence: `StallBug.out`, `NoUnreadyStart` violated, 15 states.

### S4. A readiness probe is ignored if the service has no `ports` - `internal/run.go:488-494`
- Cause: the test is `t.Ports != nil`, not `GetReadinessProbe() != nil`.
- Expected: children wait for the readiness probe.
- Observed: the service is `running` at once and queues its children. When the probe passes, line 479 queues them again with a new gen, so they restart (this second part is by reading).
- Input: `S: {command: [srv], readinessProbe: "http://localhost:8080/ok"}`, `C: {dependencies: [S]}`.
- Evidence: `NoPortsBug.out`, `NoUnreadyStart` violated, 8 states.

### S5. A late readiness result overwrites the final phase - `internal/probe.go:21-53`, `internal/run.go:476-479`
- Cause: `probeLoop` checks `ctx` before the dial but not after it, and the callback sets `running` unconditionally.
- Expected: a failed service stays failed, and kit returns an error.
- Observed: the phase goes from `failed` to `running` with no process, and children are queued. With `restartPolicy: Never`, kit can exit with **success**.
- Schedule: the dial succeeds; the process exits 1; phase `failed`; the callback sets `running` before the loop reads the pill; the loop sees all tasks complete; result success.
- Evidence: `StaleBug.out` (`RunningIsReal`, 9 states) and `StaleExit.out` (`NoFalseSuccess`, 12 states). The success case needs the main loop to lag briefly. For a policy of `Always`, `ctx` also stays live for the 3 s restart delay, which widens the window.

### S6. A probe failure stops the task for ever - `internal/run.go:467-471`, `481-482`, `546-549`
- Cause: the callback sets `failed` and cancels the run. Line 546 then takes the cancel for a normal stop, sets `cancelled` and returns before the restart code.
- Expected: "it will be restarted if not [alive]" (`internal/types/task.go:47`).
- Observed: a service with the default policy `Always` ends as `cancelled`, is never restarted, and kit waits with nothing running. With `Never`, the `failed` phase can be lost before the main loop sees it.
- Input: any service whose liveness probe reaches its failure threshold.
- Evidence: `LiveBug.out`, `NoHang` violated, 13 states. The model covers liveness; the readiness failure path has the same code.

### S7. `restartPolicy: OnFailure` is not implemented and hangs kit - `internal/run.go:560`, `288`
- Expected: a restart after a failure (`internal/types/task.go:85` lists the value).
- Observed: only `Always` restarts and only `Never` exits. After a failure nothing runs, nothing is queued and kit waits until it is interrupted.
- Input: `S: {sh: "exit 1", restartPolicy: OnFailure}`.
- Evidence: `OnFailBug.out`, `NoHang` violated, 11 states.

### S8. A log-file error on an `Always` task hangs kit - `internal/run.go:510-514`
- Expected: a restart, or an exit with an error.
- Observed: the task is `failed`, the code returns before `restart()`, and the main loop exits only for `Never`.
- Input: a service with `log: missing-dir/x.log`.
- Evidence: `LogFBug.out`, `NoHang` violated.

### S9. A cancelled semaphore wait is reported as a task failure - `internal/run.go:456-459`
- Cause: `Acquire` returns `ctx.Err()` on cancel (checked in `golang.org/x/sync` v0.22.0), and the code sets `failed` without a check for a cancel.
- Expected: `cancelled`, as at line 547.
- Observed, two triggers:
  - Re-run: jobs A and B share a semaphore with 1 seat; B waits; a watched file of B changes; the old run of B becomes `failed`; its policy is `Never`, so kit stops everything and returns `failed tasks: [B]`. Evidence: `SemaWBug.out`, 14 states.
  - Interrupt: Ctrl-C while a task waits gives a failed result, so the graph `onFailure` hook also runs. `verified/hook/hook.go:18` says that no hook runs on an interrupt. Evidence: `SemaIBug.out`, 8 states.

### S10. The documented type values `job` and `service` do not work - `internal/types/task_type.go:6-7`, `internal/types/task.go:37`, `204-207`
- Cause: the constants are `Job` and `Service`, the field comment documents `"service"` and `"job"`, and `GetType` neither normalises nor rejects a value.
- Observed: `type: job` gives `isJob = false`, so the running job does not block its children. By reading, `type: service` gets policy `Never` and is never counted as ready.
- Evidence: `SmallType.out`, `TypeRespected` violated with `x = "job"`. If only the capitalised values are meant to be valid, the defect is the comment plus the missing validation.

## Confirmed: probe and skip decisions

### D1. Probe failures are counted in total, not consecutively - `internal/probe.go:45-50`
- Expected: "Minimum consecutive failures" (`internal/types/probe.go:23`). A success must reset `failures`.
- Observed: with `failureThreshold=3`, the results fail, fail, ok, fail stop the task. A long-lived service dies after 20 failures in its whole life with the default. S6 then makes this permanent.
- Evidence: `SmallProbe.out`, `Consecutive` violated.

### D2. A task is skipped although one target is out of date - `internal/types/task.go:189-201`
- Cause: the code compares the newest target with the sources; it needs the oldest target.
- Expected: skip only if all targets are newer (comment at line 171).
- Input: mtimes `out1 = 1`, `src = 1`, `out2 = 2`. `out1` is not newer than `src`, but the task is skipped. `out1 = 1, src = 2, out2 = 3` is the clearer case of the same error.
- Evidence: `SmallSkip.out`, `SkipSound` violated.

## Confirmed: port parsing

### P1. An integer port out of range wraps - `internal/types/ports.go:31-34`
- Expected: an error, as for the string and object forms.
- Observed: `ports: -1` gives 65535; `ports: 65616` gives 80; `ports: 65536` gives 0.
- Evidence: `SmallInt.out`, `IntInRange` violated with `x = -1`.

### P2. `Unstring` and `String` use opposite orders - `internal/types/port.go:42-56`, `62-66`
- Expected: parsing the output of `String` gives the same port.
- Observed: `Unstring` reads `container:host`, but `String` writes `host:container`. `"8080:80"` parses as container 8080, host 80 and prints as `"80:8080"`.
- Evidence: `SmallTrip.out`, `RoundTrip` violated with container 8080, host 80. The code does not state which order is intended. `host:container` is the Docker convention, and if it is intended, `Unstring` is the wrong side and maps ports backwards.

### P3. Two host ports for one container port: the first is lost - `internal/types/ports.go:59-64`, `internal/proc/container.go:233`
- Input: container 80 on hosts 80 and 8080.
- Expected: both are exposed, or an error. Observed: only the last is kept, with no message.
- Evidence: `SmallMap.out`, `MapKeepsAll` violated. The model covers `Ports.Map` (Kubernetes); `container.go:233` has the same overwrite by reading.

### P4. The list of running tasks prints port 0 - `internal/run.go:327`, `internal/types/ports.go:33`
- Cause: the integer form leaves `HostPort` 0 and line 327 prints `HostPort`, not `GetHostPort()`.
- Input: `ports: 8080`. Expected `http://localhost:8080`; observed `http://localhost:0`. An object with only `containerPort` does the same.
- Evidence: `SmallLog.out`, `LogShowsHost` violated.

### P5. `ports: null` creates a port 0 - `internal/types/ports.go:31-34`
- Cause: `encoding/json` calls `UnmarshalJSON` with `null` for this type (checked in the installed `decode.go`: `indirect`, `literalStore`). Decoding `null` into an `int` gives 0 and no error.
- Input: an empty `ports:` key in YAML. Expected: no ports.
- Observed: `Ports{{0,0}}`. By reading, the task then becomes a service with policy `Always` and a TCP probe on port 0, so a job would restart every 3 s.
- Evidence: `SmallNull.out`, `NullIsEmpty` violated. The model encodes the decoder behaviour as an assumption, so this one rests mainly on the source reading.

## Hypotheses and intent questions (not confirmed)

1. `run.go:302-308`: a requested service with `restartPolicy: Never` counts as finished when it is `running`, so kit exits and stops it. The comments suggest that this may be intended.
2. `run.go:561-566`: a job with policy `Always` queues its children only after the 3 s delay and after its own restart event. If its new run starts first, the child event finds it blocked and is dropped, so the child may be delayed repeatedly.
3. `run.go:447`: the mutex wait ignores `ctx`, and there is no cancel check after it. A cancelled run of a service without ports can briefly set `running` and queue children.
4. `util/key_sema.go:27`: a semaphore with 0 seats makes `Acquire` wait until cancel, so the task hangs without an error.
5. `probe.go:27`: the connection from `net.Dial` is never closed, so each successful TCP probe leaks one until garbage collection.
6. `run.go:157-178`: `watcher.Errors` is never read. An fsnotify error could block the watcher and lose later events.
7. `server.go:160`: `wg.Add(1)` runs in the server goroutine and can race with `wg.Wait()` on an early shutdown.
8. `server.go:72-77`: the stream buffer is 100 and is filled before anything reads it, so `/events` would block for a workflow with more than 100 tasks.
9. `proc/host.go:35`: `exec.CommandContext` kills the main process with SIGKILL on cancel, which may defeat the SIGTERM grace period in `stop`.

## Files

- `tla/Sched.tla`, `tla/Small.tla`, `tla/SmallFixed.tla`: the models.
- `tla/run.sh`, `tla/gen.sh`, `tla/small.sh`: scenario runners. `tla/tr.py` prints short traces.
- `tla/*.cfg`, generated `tla/*Bug.tla` / `tla/*Fixed.tla`, and `tla/*.out` (TLC output).

## Commands run

Paths are relative to this directory. `TLC` stands for `java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC`.

1. `cat TASK.md; ls -laR . | head -100`
2. `cat -n internal/run.go`
3. `for f in ...; do echo; cat -n $f; done` over the scheduler, `util`, `verified` and `types` files. The output was cut, so I repeated it in three parts, one with `tail -n +62 | head -c 29000`.
4. The same loop over `server.go`, `proc/{proc,host,noop,container}.go`, `log_writer.go`, `types/env*.go`, `terminal.go`
5. `grep -n -i "port" internal/proc/kubernetes.go`; `sed -n 250,400p internal/proc/kubernetes.go`
6. `ls -l /opt/vb2-tools/tla2tools.jar`; `java -version`
7. `cat internal/types/task_type.go; mkdir -p tla`
8. `cat > tla/...` here-documents for `Sched.tla`, `gen.sh`, `run.sh`, `Small.tla`, `small.sh`, `tr.py`
9. `sed -i` edits on `Sched.tla`, `gen.sh`, `run.sh`, `Small.tla`; a `python3 -` inline edit of `Sched.tla` (layout error)
10. `timeout 500 sh run.sh`, twice (the first run had a model error; the outputs kept are from the second). For each scenario it runs `sh gen.sh ...` and `java -XX:+UseParallelGC -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 4 -metadir states/NAME -config NAME.cfg NAME.tla`, then `grep`/`head`/`tail` on the output.
11. `sh small.sh`, three times (the first two had a parse error). For each check: `TLC -metadir states/SmallK -config SmallK.cfg Small.tla`
12. `sed ... Small.tla > SmallFixed.tla`, then `TLC -metadir states/FK -config SmallK.cfg SmallFixed.tla` for Int, Trip, Log, Skip, Type, Probe (twice, same parse error the first time)
13. `sed`/`cp` to make `StaleExit.cfg` and `StaleExit.tla`; `TLC -metadir states/StaleExit -config StaleExit.cfg StaleExit.tla`
14. `python3 tr.py BlkBug.out GenBug.out StallBug.out NoPortsBug.out StaleBug.out LiveBug.out OnFailBug.out SemaWBug.out SemaIBug.out`; `python3 tr.py StaleExit.out | tail -9`
15. `tail`, `grep` and `sed -n` on the `.out` files and `Small.tla`
16. `grep -n` for the type names and `OnFailure` in `internal`, and for `sync`, `yaml` and `fsnotify` in `go.mod`
17. `ls -d /root/go/pkg/mod/golang.org/x/sync@*`; `sed -n 35,110p .../semaphore/semaphore.go` (module cache)
18. `ls -d` and `grep -n` on `/usr/local/go/src/encoding/json/decode.go` (installed toolchain, read only)
19. `rm -rf tla/states`; `ls`; `ls -la`
20. `cat > REPORT.md`; `wc -l REPORT.md`
