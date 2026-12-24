# Audit of the workflow engine with go2lean v0.9.0 and Lean 4.36.0

Time used: about 13 minutes of the 30.

## Summary

- 29 confirmed defects: 14 "found by reading, confirmed by tool" (group A), 15 "reading only" (group B). 6 hypotheses (group C).
- **No defect was "found by tool".** I saw each one while reading, then wrote a contract or a small system that go2lean refuted. What the tool added is a machine-checked counterexample.
- Most tool confirmations are on **extracted copies** of the logic (`lean-copy/audit/`), because go2lean cannot translate `run.go`, `probe.go`, `server.go` or `proc/`. They prove that the extracted logic breaks the property. That the extraction matches the source is my reading. Only A8, A11 and A12 also fail on the real function.
- I ran no kit binary and wrote no Go tests, so no defect was reproduced end to end.

Most important: A1, A2, A3, A4, A5, B1, B2, B3.

## A. Found by reading, confirmed by tool

"Refuted" means that `go2lean refute` ran the input in Go and in Lean and Lean proved that the contract is false. "Explore" means that `go2lean explore` printed a failing schedule.

### A1. A child with two parents runs twice - `internal/run.go:564-580`, `436` (also `448-449`, `488-489`)
A parent sets `succeeded` (564), runs its `onSuccess` hook (568), and only then increments its gen (436) and queues the child.
- Schedule: jobs A and B, C depends on both, A has a 5 s `onSuccess` hook. A succeeds and its hook starts. B succeeds and queues C. Both parents are `succeeded`, so C starts, and A's gen is recorded as 0. A's hook ends, the gen becomes 1, and A queues C. `dispatches.fresh` sees 1 > 0.
- Expected: C runs once (the purpose of `dispatch.go`). Observed: the first run of C is cancelled, or C runs again if it had finished.
- Without a hook the window is small but it exists.
- Evidence: explore `audit/sched.Diamond`: PANIC (second start) after 44 steps. `DiamondFixed`, with phase and gen changed in one step: no panic in 230 reachable states.

### A2. A task that a probe stops is never restarted - `internal/run.go:477-483`, `490-493`, `556-559`
On a probe failure the callback sets `failed` and cancels the run context. `p.Run` returns, line 556 sees `Canceled`, sets `cancelled` and returns before the restart and before the `onFailure` hook.
- Input: a service with a `livenessProbe` that starts to fail, default policy `Always`.
- Expected: a restart (`types/task.go:47`: "it will be restarted if not"). Observed: the final phase is `cancelled`, with no restart and no hook, and kit keeps running. With policy `Never`, kit exits with an error only if the main loop handles the event before `failed` is overwritten.
- Evidence: refuted `FinalPhase(true, true, "Always")` = `("cancelled", false)`.

### A3. One failed readiness probe re-runs all the children - `internal/probe.go:45-57`, `internal/run.go:486-489`
`successes` goes to 0 on each failure, so `successes == threshold` is true again after any single failure, without the failure threshold being reached. Each time, `readyFunc(true)` calls `queueChildren`, which increments the gen, so `fresh` accepts the event.
- Input: defaults (success 1, failure 20) and probe results ok, fail, ok.
- Expected: "ready" is reported once. Observed: twice, and running children are cancelled and started again.
- Evidence: refuted `ReadyCalls([true false true], 1, 20)` = `(2, 0)` (by `native_decide`, which trusts the Lean compiler).

### A4. A service with a readiness probe and no `ports` is ready at once - `internal/run.go:499-504`
Only `t.Ports` is tested, not the probe.
- Input: `readinessProbe: http://localhost:8080/ready`, no `ports` (`GetType` makes it a service).
- Expected: `starting`, and children wait for the probe. Observed: `running`, children are queued at once, and they are queued again when the probe succeeds, so they run twice.
- Evidence: refuted `ReadyWithoutPorts(false, true)` = `true`.

### A5. kit stops a requested service as soon as it runs - `internal/run.go:306-316`, `320-325`
A running service counts as complete, and it leaves `pendingTasks` unless its policy is `Always`.
- Input: `kit web`, where `web` is a service with `restartPolicy: Never` or `OnFailure`.
- Expected: the service keeps running. Observed: "exiting because all requested tasks completed", then `cancel()`.
- Evidence: refuted `RemovedFromPending("running", true, "Never")` = `true`.

### A6. A stalled service that is still starting no longer blocks its dependents - `internal/task_node.go:56-61`, `129`
`starting` becomes `stalled`, and `phase.Blocked("stalled", false)` is false. The main loop also counts it as running (`run.go:306`).
- Schedule: service S prints nothing for 30 s before it is ready. Its dependent D gets an event (a watched file, or another parent that finishes).
- Expected: D is blocked until S is ready. Observed: D starts. kit can also print "all requested tasks are running".
- Evidence: refuted `StalledThenBlocked("starting", false)` = `false`. `phase.Blocked` itself was proved to meet its comment, so the fault is in its use.

### A7. A write to a target hides a source change - `internal/run.go:161-171`, `177-184`
All events share one debounce timer, and the target test runs in the timer for the last event only.
- Schedule: `src/a.go` is written, then a target in a watched directory is written less than 100 ms later.
- Expected: a re-run. Observed: the second event replaces the first timer and is then ignored, so the change is lost.
- Evidence: refuted `Debounce(false, true)` = `false`.

### A8. Task types in lower case are neither job nor service - `internal/types/task.go:214-217`, `37`; `internal/task_node.go:129`
The field comment says `"service" or "job"`; the constants are `Service` and `Job`, and `Validate` does not check.
- Input 1: `type: job`. Observed: a running job does not block its dependents.
- Input 2: `type: service`. Observed: the default policy is `Never` instead of `Always`, and the service never counts as ready.
- Expected: accept the documented values, or reject them.
- Evidence: refuted `RunningBlocks("job")` = `false`. On the real `Task.GetType`, the proof stops at the goal `t.Type = "Job" ∨ …`.

### A9. The children of a `restartPolicy: Always` job start late, or stay blocked - `internal/run.go:577-580`
`restart()` waits 3 s and queues the parent. `queueChildren()` comes after it.
- Schedule: the parent succeeds; 3 s later its own restart event is queued, then the child event. The main loop starts the new run, which sets `waiting` before the child event is handled.
- Expected: children start when the parent succeeds. Observed: always at least 3 s late, and in this schedule blocked and dropped until a later cycle.
- Evidence: explore `audit/always`: PANIC (the child finds its parent `waiting`) after 19 steps.

### A10. The printed URL has port 0 - `internal/run.go:334`
`port.HostPort` is printed, not `GetHostPort()`.
- Input: `ports: 8080` (a number: `types/ports.go:33` sets only `ContainerPort`), or `{containerPort: 8080}`.
- Expected: `http://localhost:8080`. Observed: `http://localhost:0`.
- Evidence: refuted `PrintedPort({8080 0})` = `0`. The real `GetHostPort` was not reported as failing.

### A11. Port numbers out of range are changed silently - `internal/types/ports.go:33`, `internal/types/probe.go:92`
- Input 1: `ports: 70000`. Expected: an error. Observed: port 4464.
- Input 2: probe `tcp://localhost:99999`. Expected: an error. Observed: port 65535 (`ParseUint` gives the maximum with an ignored error). `types/http_get_action.go:30` has the same pattern.
- Evidence: refuted `PortFromInt(70000)`, and the **real** `types.parsePort("99999")` = 65535.

### A12. Probe timing values are not validated - `internal/types/probe.go:79-87`, `130-149`
- Input 1: `tcp://localhost:80?period=500ms`. Observed: 0, which means the default of 5 s. `period=5` is a parse error, is ignored, and also gives 5 s.
- Input 2: `failureThreshold: -1`. Observed: the threshold is never reached, so the probe never fails.
- Input 3: `periodSeconds: -1`. Observed: `time.Sleep` returns at once, so the loop probes without a pause.
- Evidence: refuted `PeriodSeconds(500)` = 0 and `Failure(-1)` = -1. On the real methods, the proofs stop at `0 < p.FailureThreshold` and `0 < p.PeriodSeconds * 1000000000`.

### A13. `/events` hangs with more than 100 tasks - `internal/server.go:78-88`
The handler puts one message per node in a channel of capacity 100 before anything reads it.
- Input: a subgraph of 101 tasks, and any client of `/events`.
- Expected: a stream. Observed: the handler blocks for ever at line 87, also after the client disconnects.
- Evidence: explore `audit/evt100` (scaled to capacity 2 and 3 nodes): DEADLOCK after 3 steps.

### A14. The last line of output is lost if it has no newline - `internal/log_writer.go:25-32`
Nothing flushes the buffer when the process ends.
- Input: `sh: printf 'error: x'; exit 1`, with no `log`.
- Expected: `error: x` on the console. Observed: nothing on the console (the log file has it).
- Evidence: refuted `LastLine("abc")` = 3 bytes left (by `native_decide`).

## B. Reading only

### B1. The grace period is not respected on the host - `internal/proc/host.go:35-42`, `57-62`
`exec.CommandContext` has the default `Cancel`, which is `Process.Kill` (seen in `os/exec/exec.go:501`). When the context ends, the process gets SIGKILL at the same time as the SIGTERM from `stop`.
- Input: a server with a SIGTERM handler, `terminationGracePeriodSeconds: 30`, then Ctrl-C.
- Expected: up to 30 s to stop. Observed: killed at once.

### B2. Child processes can survive kit - `internal/proc/host.go:57-63`, `72-77`
`Run` returns after `cmd.Wait` and does not wait for the goroutine that sleeps for the grace period and then kills the group.
- Input: `sh -c '(trap "" TERM; sleep 1000) >/dev/null 2>&1 & wait'`, then Ctrl-C.
- Expected: the group is killed after the grace period. Observed: the shell is dead, kit's `wg.Wait` returns, kit exits before the SIGKILL, and the child stays.

### B3. An interrupt makes a task that waits for a semaphore "failed" - `internal/run.go:466-468`
- Schedule: `semaphores: {s: 1}`; A holds `s`, B waits; Ctrl-C, or a normal `cancel()`.
- Expected: B is `cancelled`, as at line 556. Observed: B is `failed`, `RunSubgraph` returns "failed tasks: [B]", and the graph `onFailure` hook runs.
- The model (`untranslated/semacancel`) was rejected: this version has no `select` in a system.

### B4. A failed log file or semaphore leaves a dead task - `internal/run.go:466-468`, `520-523`
These paths return with no restart and no hook.
- Input: a service (policy `Always`) with `log: missing-dir/x.log`. Expected: a retry or an exit. Observed: `failed` for ever, and kit does not exit.

### B5. `log: /dev/null` makes a task fail - `internal/run.go:542-544`
`file.Sync()` on `/dev/null` gives EINVAL (`dd ... of=/dev/null conv=fsync` here: "Invalid argument"). The writer returns the error, so `cmd.Wait` fails. `types/task.go:41` documents `/dev/null` as a value.
- Input: `sh: echo hi`, `log: /dev/null`. Expected: succeeded. Observed: `failed`.

### B6. `ports:` with no value makes a service on port 0 - `internal/types/ports.go:31-34`
`encoding/json` calls `UnmarshalJSON` with `null`; `null` into an int gives no error and 0.
- Input: `ports: null` (or an empty `ports:` in YAML). Expected: no ports. Observed: `Ports{{0 0}}`, so a job becomes a service that waits for port 0.
- Related: an empty `args:` or `dependencies:` fails, because `types/strings.go:28-33` reads `""` as CSV and gets EOF.

### B7. `envfile: .env` is rejected - `internal/types/envfile.go:10`
`type Envfile Strings` does not inherit `UnmarshalJSON`, so only a list works.
- Input: `envfile: .env`. Expected: accepted, as for the other string lists. Observed: "cannot unmarshal string".

### B8. A change inside a watched directory is skipped - `internal/types/task.go:179-187`
`Skip` reads the modification time of the directory, which does not change when a file in it is edited.
- Input: `watch: src`, `targets: bin/app`; build, then edit `src/main.go`. Expected: a rebuild. Observed: the watcher queues the task, and `Skip` returns true.

### B9. Each TCP probe leaks a connection - `internal/probe.go:27`
The connection from `net.Dial` is not closed. Probes continue after success, so a service with ports leaks one every 5 s until the garbage collector closes it.

### B10. A probe with no action crashes kit - `internal/probe.go:42`
- Input: `readinessProbe: {periodSeconds: 1}`. Expected: a validation error. Observed: a panic in a goroutine, which ends kit without stopping its tasks.

### B11. The stall timer does not start with the task - `internal/run.go:213-222`
The timers start with kit and are reset only by output.
- Schedule 1: a silent task starts 31 s after kit. The timer fired while the task was `pending`, so it is never marked stalled.
- Schedule 2: it starts at 29 s and is marked "no output for 30s" after 1 s.

### B12. A manifest without `matchLabels` or template labels crashes kit - `internal/proc/kubernetes.go:188-192`, `199-203`
`NestedMap` gives a nil map if the field is absent, and the code writes to it.
- Input: a Deployment whose selector has only `matchExpressions`. Expected: applied, or an error. Observed: panic.
- Tool: `check` could not prove the obligation `matchLabels.live = true` (the map is not nil), which agrees. `refute` with `nil` did not confirm it: it used an empty map.

### B13. The wait for a deleted resource cannot be cancelled - `internal/proc/kubernetes.go:242-248`
- Schedule: Ctrl-C while kit waits for a resource with a finalizer. Expected: kit stops. Observed: each `Get` returns a context error, never NotFound, so the loop and `wg.Wait` never end.

### B14. Image build errors are ignored - `internal/proc/container.go:88-96`
Docker reports a failing build step inside the response stream, and the code only copies the stream.
- Input: a Dockerfile with `RUN false`, and an old image with the same tag. Expected: "failed to build image". Observed: the old image is started. The pull at 135-143 has the same pattern.

### B15. A changed build context does not rebuild the image - `internal/proc/container.go:46-47`, `65`, `78`
The hash covers only the task's configuration. An existing container skips the build.
- Input: `image: ./web`; run, edit `web/Dockerfile`, run again. Expected: a new image. Observed: the old container starts. Workflow-level `env` changes are missed too.

## C. Hypotheses

1. **A late probe result overwrites the final phase** (`probe.go:21-54`, `run.go:486-489`). The context is checked before the dial and not after it. Explore `audit/lateprobe` shows `running` written after `cancelled` (PANIC after 14 steps). I did not establish how likely this is, as the dial must succeed when the run ends.
2. **Two port-forwards for one host port** (`kubernetes.go:346-350`): `Load` then `Store`. Explore `audit/portfwd` shows both goroutines active (PANIC after 22 steps). In practice the second listen probably fails and is logged. Log tailing (306-310) has the same pattern, which would give duplicate lines.
3. **A re-run is lost while a service is `starting`** (`run.go:376-383`). The gens are recorded before the event is dropped, so the service keeps the old output of its parent. The comment says that not starting again is intended.
4. **The watcher stops after an error** (`run.go:156-187`). `watcher.Errors` is not read, and `sendError` in this fsnotify version blocks until it is.
5. **`tty: true` loses output** (`container.go:206`). `StdCopy` expects a multiplexed stream, and a TTY stream is raw.
6. **A used UI port crashes kit** (`server.go:177-178`): `panic(err)` in a goroutine while tasks run.

## What was proved

- `verified/envvar.IndexEq` returns the first `=` or -1 (with a proof by hand), `verified/hook.ForTask` and `ForGraph`, and `verified/phase.Blocked` meet the contracts that I wrote from their comments. No defect there.
- `types.HTTPGetAction.GetPort`, `types.Port.GetHostPort` and the `types.Lifecycle` getters gave no errors, but the package check as a whole failed.
- Other failures in `internal/types` are missing preconditions (non-nil receivers, index ranges, string sizes below 2^63), not defects.

## What the tool could not handle

| Code | Reason |
|---|---|
| `run.go`, the main loop | `context`, timers, `select`, closures with shared state, `any` events. Only hand-made models |
| `probe.go` | `context.Context` has no model; channels in an ordinary function |
| `dag.go`, `dispatch.go` | closures that change captured variables; maps of slices or maps. **Not verified**: I found no defect by reading |
| `util/key_sema.go` | `runtime.NumCPU`, `semaphore.Weighted`, `sync.Map` in a struct |
| `server.go`, `proc/*` | HTTP, processes, Docker and Kubernetes clients. Not attempted beyond `needs` and `check`, except `evt100` and `SetLabel` |
| `types.Task` | `metav1.Duration` is from another module. I replaced it with `time.Duration` in the copy |
| Systems in v0.9.0 | No `select`, function literals, `panic` or calls. The docs in `/opt/vb3-tools/src` describe a newer version. I used channels of capacity 1 as locked variables and a double `close` as an assertion |
| `refute` | Cannot make a `Probe`, `*Task` or `*Spec`, and failed on a struct with a field named `Type`. I used extracts |

Real time, signals and files are outside the model, so B1, B2, B5, B8 and B11 are out of reach.

## Notes on the trial

- `/opt/vb3-tools/README.md` and the go2lean docs mention that go2lean was used on kit before, and name examples copied from it. I did not open those examples.
- One `pgrep` also listed a process of another session. I did not use it.
- The first check fetched the go2lean library from GitHub, as the task allows. `GOPROXY=off` was set for Go modules.
- Files that I made: `lean-copy/` (annotated copy and `audit/` models), `untranslated/`, `annotate.py`, `env.sh`, `*.log`, `tmp/`, `gocache/`.

## Commands

All in this directory or `lean-copy/`. `env.sh` sets the tool paths, `TMPDIR`, `GOCACHE`, `GOFLAGS=-mod=mod` and `GOPROXY=off`. Output filters (`grep`, `sed`, `cut`, `head`, `tail`) and `date` are left out.

```
cat TASK.md; ls -laR .
cat /opt/vb3-tools/README.md; ls /opt/vb3-tools
cat -n internal/*.go internal/util/*.go internal/proc/*.go internal/types/*.go internal/verified/*/*; cat go.mod
ls /opt/vb3-tools/src/go2lean{,/docs,/examples}; wc docs/*.md README.md; cat README.md   (go2lean)
ls -R /opt/vb3-tools/smoke/go2lean; cat smoke/go2lean/{lakefile.toml,lake-manifest.json,bad/m.go}
sed docs/contracts.md; awk docs/subset.md (Concurrency); grep docs/agents.md               (go2lean)
ls and cat examples/{pooldeadlock,mutex,cancel}/*.go, examples/{binsearch,sort}/*_proofs.lean (go2lean)
mkdir -p lean-copy tmp gocache; cp -r internal go.mod go.sum lean-copy/
which go; go version; go2lean init; go2lean needs ./...
python3 ../annotate.py                                  # adds the contracts to the copy
go2lean needs ./...; go2lean help; go2lean explore -h
sed -i ... internal/types/task.go                       # metav1.Duration -> time.Duration, in the copy
go2lean check -no-lock ./internal/verified/...          # no such flag
go2lean needs ./internal/types
go2lean check ./internal/verified/... ./internal/types  # check-1.log
mkdir -p audit/...; cat > audit/*/*.go; sed -i audit/pure/pure.go; go vet ./audit/...   (vet 3 times)
go2lean explore ./audit/{sched,evt100,semacancel,lateprobe,portfwd}  # rejected, or library not built yet
go2lean version; go version -m /opt/vb3-tools/bin/go2lean
mkdir ../untranslated; mv audit/semacancel ../untranslated/; python3 (edit of audit/sched)
pgrep -af "go2lean|lake"
go2lean explore ./audit/{sched,evt100,lateprobe,portfwd}             # library not built yet
dd if=/dev/zero of=/dev/null bs=1 count=1 conv=fsync
go list -m -f '{{.Dir}}' github.com/fsnotify/fsnotify; grep backend_inotify.go
go env GOROOT; grep os/exec/exec.go, strconv/atoi.go (not there), encoding/json/decode.go
go2lean explore ./audit/{sched,evt100,lateprobe,portfwd}             # explore.log
go2lean check ./audit/pure                                           # check-pure.log
go2lean refute ./audit/pure.PortFromInt 70000                        # refute.log, to types.Spec
go2lean refute ./audit/pure.PrintedPort 'Port{ContainerPort: 8080}'
go2lean refute ./audit/pure.ParsePort '"99999"'
go2lean refute ./audit/pure.StalledThenBlocked '"starting"' false
go2lean refute ./audit/pure.RemovedFromPending '"running"' true '"Never"'
go2lean refute ./audit/pure.ReadyCalls '[]bool{true,false,true}' 1 20
go2lean refute ./audit/pure.SetLabel nil '"web"'                     # not a counterexample
go2lean refute ./audit/pure.FinalPhase true true '"Always"'
go2lean refute ./audit/pure.Debounce false true
go2lean refute ./audit/pure.LastLine '[]byte("abc")'
go2lean refute ./audit/pure.ReadyWithoutPorts false true
go2lean refute ./internal/types.parsePort '"99999"'
go2lean refute ./internal/types.Probe.GetFailureThreshold 'Probe{FailureThreshold: -1}'   # cannot make the value
go2lean refute ./internal/types.Probe.GetPeriod 'Probe{PeriodSeconds: -1}'                # the same
go2lean refute ./internal/types.Task.GetType '&Task{Type: "service"}'                     # the same
go2lean refute ./internal/types.Spec.GetTerminationGracePeriod '&Spec{}'                  # the same
cat internal/types/types_proofs.lean internal/verified/envvar/envvar_proofs.lean; grep -c sorry
go2lean needs ./internal; go2lean check ./internal/util ./internal/proc
mkdir -p audit/always audit/pure2; cat > audit/{always,pure2}/*.go
go2lean explore ./audit/always   (2 times)
go2lean refute ./audit/pure2.GetType 'Task{Type: "service"}'         # refute2.log; Lean syntax error
go2lean refute ./audit/pure2.RunningBlocks '"job"'
go2lean refute ./audit/pure2.Failure -1
go2lean refute ./audit/pure2.PeriodSeconds 500
python3 and sed -i (proof of IndexEq in envvar_proofs.lean), then
go2lean check ./internal/verified/... ./internal/types               # check-2.log, 5 times
cat > REPORT.md; the final checks below
find internal go.mod go.sum LICENSE -newer TASK.md; grep in check-2.log; ls -a; wc REPORT.md
grep "Built internal" check-1.log check-2.log   # which proofs built
```
