# Audit: scheduler and port parsing

**Method.** The source was read, then small TLA+ models of the relevant code paths were checked with TLC 2.19. No Go was run.
"Confirmed" means TLC gave a counterexample on a model written by hand from the cited lines. It does not mean the failure was reproduced in the Go binary.
Where a model has a `Fixed` switch, the property fails on the code as written and holds with the suggested cause removed.
Models and configs are in `models/`, and TLC output is in `models/out/`. Production files were not changed.

Severity is my judgement. Paths are relative to `internal/`.

## Confirmed: scheduler

### S1. A cycle with no root is not detected, and the run hangs (high)
- **Where:** `dag.go:68-69`. DFS starts only at nodes with no parents.
- **Input:** `a: {dependencies: [a]}`, or `a` depends on `b` and `b` depends on `a`.
- **Expected:** "dependency cycle detected".
- **Observed:** `findCycle` returns nil. No node is parentless, so `run.go:92-96` queues no event and the main loop waits until it is interrupted.
- **Evidence:** all 512 graphs on 3 nodes. `Cycle_Detects_FALSE` gives `{<<1,1>>}`, and `Cycle_AcceptedCanStart_FALSE` gives an accepted graph with no start node. Both pass when DFS starts from every node.

### S2. Semaphore seat is leaked when a run is cancelled or its log file cannot be created (high)
- **Where:** `run.go:535-538` and `run.go:499-503` return before the only `Release`, at `run.go:540-542`.
- **Schedule:** `semaphores: {s: 1}`. Task T has `semaphore: s` and `watch`. T holds the seat, a watched file changes, and T is cancelled.
- **Expected:** the seat is returned.
- **Observed:** the seat is lost, so T's next run and every other user of `s` wait for ever. With N seats this takes N cancellations.
- **Evidence:** `Sema_cancel_FALSE` and `Sema_log_FALSE` end with no holder and `free = 0`. Both pass with release on every exit.

### S3. Re-triggering a task that is waiting for a semaphore can end the whole workflow (high)
- **Where:** `run.go:446-448`. Any `Acquire` error, including cancellation, sets "failed". `run.go:283-285` then cancels everything if the policy is Never, which is the default for jobs.
- **Schedule:** another task holds the only seat and job T waits. T's watched file changes, `doCancel` makes `Acquire` return `context canceled`, and T becomes "failed". The main loop handles the poison pill before T's next run sets "waiting".
- **Expected:** T is "cancelled" and re-run.
- **Observed:** the workflow exits with failure. This is a race. By reading, a normal shutdown while T waits also reports T as failed.
- **Evidence:** `Sema_kill_FALSE`, 5 states. It passes when a cancelled acquire maps to "cancelled".

### S4. With `restartPolicy: Always`, a successful task restarts before its children are queued (high)
- **Where:** `run.go:552-556`. `restart()` blocks for 3 s and queues the task itself, and only then does `queueChildren()` run.
- **Input:** job P with `restartPolicy: Always`, and C with `dependencies: [P]`.
- **Expected:** C starts when P succeeds.
- **Observed:** C is delayed by at least 3 s. If P's next run sets "waiting" (`run.go:413`) before the main loop handles C's event, C is blocked and the event is dropped. This can repeat on every cycle, so C may never run.
- **Evidence:** `Restart_order_FALSE` shows the restart event first. `Restart_live_FALSE` is a loop in which C never runs, under weak fairness. Both pass with `queueChildren()` first.

### S5. A task with two parents can still run twice (medium)
- **Where:** `run.go:552` with `run.go:416` (also `467-468`, `481-482` and `428-429`). The phase becomes visible before `nextGen()`, and the dedupe in `dispatch.go:16-27` relies on the generation.
- **Schedule:**
  1. A succeeds, increments its gen and queues C.
  2. B sets "succeeded" but has not yet run `nextGen()`.
  3. The main loop handles A's event. C is unblocked, so it starts and records `{A:1, B:0}`.
  4. B sets gen 1 and queues C. `1 > 0` counts as fresh.
- **Expected:** one run of C.
- **Observed:** C is cancelled if still active, and is started a second time.
- **Evidence:** `Diamond_once_FALSE`, 9 states. It passes when gen is incremented before the phase is set, and C still always runs (`Diamond_live_TRUE`).

### S6. A service that fails its liveness or readiness probe is never restarted (high)
- **Where:** `run.go:456-461` and `469-472` set "failed" and cancel the run's own context. `run.go:535-538` then treats this as an external cancel.
- **Input:** a service with the default policy (Always) whose probe reaches `failureThreshold`.
- **Expected:** a restart. `types/task.go:47` says "it will be restarted if not".
- **Observed:** "failed" is overwritten by "cancelled" and `restart()` is not reached. The service stays down. With policy Never, the failure can also be overwritten before the main loop sees it.
- **Evidence:** `Probe_live_FALSE`, 7 states. It passes when a probe cancel is told apart from an external cancel.

### S7. A probe still running after a crash can abort the pending restart (medium)
- **Where:** `run.go:489-497`. `ctx` stays live during the 3 s wait, so `probeLoop` keeps probing the dead process, and its callback cancels the context that `restart()` selects on.
- **Schedule:** a service with `failureThreshold: 1, periodSeconds: 1` crashes. A probe fails within the 3 s window and calls `cancel()`, and `restart()` takes `<-ctx.Done()`.
- **Expected:** a restart after 3 s.
- **Observed:** the service stays "failed" for good. With the default threshold (20) this needs earlier consecutive failures.
- **Related effect:** a successful probe already in flight when the process dies overwrites "failed" with "running" and releases the children.
- **Evidence:** `Probe_window_FALSE` and `Probe_late_FALSE`. Both pass when probes are ignored once the process has exited. This is separate from S6, because changing line 535 alone does not fix it.

### S8. One transient readiness failure restarts all dependents (medium)
- **Where:** `probe.go:45-54` with `run.go:465-468`. Any single failure resets `successes`, so the next success equals the threshold (default 1) and fires the callback again.
- **Schedule:** probe results ok, fail, ok, with the default thresholds.
- **Expected:** nothing changes, because the probe never reached `failureThreshold` (see `types/probe.go:21-24`).
- **Observed:** `queueChildren()` runs again with a new gen. The child event is fresh, so running children are cancelled and restarted.
- **Evidence:** `Probe_blip` reaches gen 2 in run 1.

### S9. `unstall` never restores "starting" (medium)
- **Where:** `task_node.go:71`. It uses `HasSuffix(msg, "starting")`, but `task_node.go:59` puts the phase at the start of the message and ends it with "or more".
- **Schedule:** a service with a port is silent for 30 s while "starting", then prints one line before its port opens.
- **Expected:** the phase returns to "starting".
- **Observed:** the phase becomes "running". The service then counts as ready for `blocked()` and for the exit rule.
- **Evidence:** `Stall_unstall_FALSE`, 3 states. It passes with a prefix test.

### S10. A service that stalls while starting counts as ready (medium)
- **Where:** `verified/phase/phase.go:10-11` and `run.go:294-297`. "stalled" is treated as "running", although `markStalled` also accepts "starting".
- **Schedule:** service S is not ready and stalls after 30 s. Another parent of C then queues C.
- **Expected:** C is blocked until S is ready.
- **Observed:** C starts. If S has a policy other than Always, the next poison pill can end the workflow with "all requested tasks completed".
- **Evidence:** `Stall_blocks_FALSE` and `Stall_exit_FALSE`. Fixing S9 alone does not fix this.

### S11. A second event does not cancel a run that is still queued (low)
- **Where:** `run.go:368` with `377-381`. The cancel function is installed only after the goroutine gets `node.mu`.
- **Schedule:** two events for job T are handled before the first goroutine calls `setCancel`.
- **Expected:** the first run is superseded.
- **Observed:** both runs complete, one after the other.
- **Evidence:** `Queued_FALSE`, 7 states. It passes when the main loop installs the cancel function.

## Confirmed: ports

### P1. An integer port is silently truncated to 16 bits (medium)
- **Where:** `types/ports.go:33`, `uint16(i)`.
- **Input:** `"ports": 70000` gives port 4464, `65536` gives 0 and `-1` gives 65535.
- **Expected:** an error, as the string `"70000"` already gives.
- **Evidence:** `Ports_IntNotTruncated`. The string path is clean (`Ports_StringNotTruncated`).

### P2. An out-of-range probe port is silently clamped (medium)
- **Where:** `types/probe.go:91-94`. The same pattern is at `types/http_get_action.go:30`, which has no caller here.
- **Input:** `"readinessProbe": "tcp://localhost:70000"`.
- **Expected:** a parse error.
- **Observed:** port 65535 is probed. `ParseUint` returns the maximum value with its range error, and that error is dropped.
- **Evidence:** `Ports_ProbePortNotClamped`. TLC's printed witness is negative, which `url.Parse` would reject; 70000 is in the same model domain and is the reachable case.

### P3. The default readiness probe dials the container port, not the host port (high)
- **Where:** `types/task.go:111`. The dial is to `localhost`, at `probe.go:27`.
- **Input:** a container task with `ports: "80:8080"` (container 80, host 8080).
- **Expected:** probe `localhost:8080`, because `proc/container.go:232-235` publishes the host port.
- **Observed:** it probes `localhost:80`. The service is never ready, and after 20 failures it is cancelled and not restarted (S6). It could also pass wrongly if something else listens on port 80.
- **Evidence:** `Ports_ProbeDialsHostPort`, with witness container 1, host 80.

### P4. The start-up message prints port 0 (low)
- **Where:** `run.go:321` uses `port.HostPort` instead of `GetHostPort()`.
- **Input:** `"ports": 8080`, or `[{"containerPort": 8080}]`.
- **Expected:** `http://localhost:8080`.
- **Observed:** `http://localhost:0`.
- **Evidence:** `Ports_PrintedPortRight`.

### P5. A null `ports` value creates port 0 (medium)
- **Where:** `types/ports.go:31-34`. `json.Unmarshal(null, &i)` succeeds and leaves `i = 0`.
- **Input:** `"ports": null`.
- **Expected:** no ports.
- **Observed:** one port, 0. The task becomes a service whose readiness probe dials `localhost:0`, so a plain job is never considered ready or complete normally.
- **Evidence:** `Ports_NullIsNoPort`. I also read `encoding/json` `indirect`/`literalStore`, which do call `UnmarshalJSON` for null on this type.

### P6. Integers inside a port list are rejected (low)
- **Where:** `types/port.go:31-34` decodes any non-object into a string.
- **Input:** `"ports": [8080]` is an error, while `8080`, `"8080"` and `["8080"]` are accepted.
- **Expected:** the same treatment as the scalar form. This is an inconsistency; no document in the tree promises the list form.
- **Evidence:** `Ports_IntListAccepted`.

## Confirmed behaviour, intent unclear

- **I1. Lower-case `type` values.** `types/task.go:37` documents `"service"` and `"job"`, but `types/task_type.go:6-7` compares with `"Service"` and `"Job"`, and nothing validates the value. With `type: service`, the task follows the job path and is never complete while running. With `type: job`, it does not block dependents while running. Evidence: `Exit_RunningServiceCompletes`, `Exit_RunningJobBlocks`.
- **I2. Services with `restartPolicy: Never` or `OnFailure`.** `run.go:300-312` ends the workflow as soon as the requested service is running, and logs "all requested tasks completed". This stops the live service. Evidence: `Exit_LiveServiceIsNotFinished`.

## Hypotheses (from reading only, not modelled)

- **H1.** `types/ports.go:59-65` and `proc/container.go:233`: `"80:8080 80:9090"` keeps only the last host port.
- **H2.** `proc/host.go:35`: `exec.CommandContext` sends SIGKILL to the process on cancel, at the same time as `stop` sends SIGTERM. The main process would get no termination grace period.
- **H3.** `probe.go:27`: the TCP connection is never closed, so each successful TCP probe leaks a descriptor until garbage collection.
- **H4.** `server.go:72-77`: with more than 100 tasks, `/events` fills its 100-slot buffer before anything reads it and blocks for ever.
- **H5.** `run.go:153-177`: `watcher.Errors` is never read, and an early return (for example, the browser fails to open) closes `watcher.Events` while the goroutine still selects on it, which may spin.
- **H6.** `types/probe.go:84-87`: sub-second periods such as `period=500ms` become 0 and fall back to the 5 s default.

## Checked with no defect found

- No false cycle reports, on all 3-node graphs.
- String ports `"c"` and `"c:h"` parse without truncation on the boundary values sampled.
- `Port.String()` keeps the effective mapping when parsed again, on the same samples.
- In the two-parent model, the child always runs at least once.

## Limits

- The models are small and split by concern: 2 parents, 1 to 3 runs, 3-node graphs and sampled port values. Interactions between concerns were not explored.
- The main loop's handling of one event is atomic in the models, so races inside one event are not covered.
- Timing is abstract. The models show that a schedule is possible, not how likely it is.
- S8, P1-P6, I1 and I2 have no `Fixed` variant.
- `proc/container.go` and `proc/kubernetes.go` were read but not modelled.

## Commands run

All in this directory unless a path is shown. The Go toolchain was located but never executed.

```
cat TASK.md; ls -laR . | head -60
cat -n of run.go, dag.go, dispatch.go, task_node.go, probe.go, server.go, log_writer.go, func_writer.go, terminal.go,
  proc/*.go, types/*.go, util/*.go, verified/**/*.go   (some twice: the first output was cut; run.go also with the file reader)
find verified util -type f; ls internal/types
head -8 go.mod
grep -rn "sort\.\|HTTPGetAction) Unstring\|\.Unstring(\|execInContainer(\|HostPort\|GetHostPorts\|\"stalled\"\|\"service\"\|'Service'\|containerPort" internal | grep -v "^internal/types/port"
ls /opt/vb2-tools; java -version; which go; ls -d /usr/local/go /root/go/pkg/mod /root/sdk
cat /usr/local/go/VERSION
grep -n (indirect, literalStore) /usr/local/go/src/encoding/json/decode.go
grep -n (CommandContext) /usr/local/go/src/os/exec/exec.go
grep -n (ErrRange, rangeError) /usr/local/go/src/strconv/atoi.go      # file not found
mkdir -p models; cat > models/{Cycle,Diamond,Sema,Restart,Probe,Stall,Queued,Exit,Ports}.tla, models/run.sh, models/all.sh
chmod +x models/run.sh models/all.sh
models/all.sh        # 1st: every run failed, unsupported TLC option
sed -i 's/ -noGenerateSpecTE//' models/run.sh
models/all.sh        # 2nd: some models failed on my own syntax/precedence errors
sed -i -E (bullet alignment) models/{Diamond,Sema,Restart,Probe,Queued}.tla
python3 - (parentheses in Sema.tla, definition order in Stall.tla)
grep -n "ELSE" models/*.tla
models/all.sh        # 3rd: the results reported here
  # each case runs, from models/:
  # java -Djava.io.tmpdir=$PWD/meta -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir meta/NAME -config NAME.cfg MODULE.tla
tail -25 models/out/{Stall_unstall_FALSE,Sema_kill_FALSE}.txt
awk/sed/tr over models/out/*.txt to print the counterexamples
rm -rf models/meta
grep -h "TLC2 Version" models/out/*.txt | sort -u
find . -newer TASK.md -type f -not -path './models/*'
git status --short .    # not a git repository
cat > REPORT.md
```
