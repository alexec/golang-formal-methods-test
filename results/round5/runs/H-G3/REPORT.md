# Audit of the workflow engine with Gobra

Technique: Gobra v26.09 on annotated copies in `gobra/`. No production file was changed, and no Go test was written or run.
Time used: about 13 of 30 minutes.

## Summary

- **Gobra revealed no defect first.** Each defect was seen by reading. Contracts were then written for the suspicious code. Gobra rejected 23 assertions, which support the 20 items in findings 1 to 18.
- No production file verified unchanged, and Gobra could not load run.go at all. The scheduler results are for **hand-extracted sequential fragments**, in which channels, timers, contexts and
  processes are plain fields or trusted stubs. A failed contract there shows that the statement order permits the bad state. It is not a run of the real program.
- "Confirmed" below means that Gobra refuted the contract on such a fragment **and** the source line shows the same step. "Hypothesis" means reading only.
- Gobra reports an unproved assertion, not a counterexample. The concrete inputs and schedules were written by hand.
  For findings 1, 2, 4, 6, 7, 11, 13 and 15 a control with the repair (or, for 15, the range check) verifies, so those contracts can be satisfied.

## Confirmed findings

Provenance of 1 to 17: **found by reading, confirmed by tool** (the exact limits are given with each finding).

### 1. A child with two parents runs twice (run.go:564-580, 436; dispatch.go:16)
- Expected: each parent succeeds once, so the child runs once (dispatch.go:12-15 states this aim).
- Observed: phase becomes `succeeded` at line 564, but `gen` increases only in `queueChildren` at line 580. The `onSuccess` hook (line 568), and with policy `Always` the 3 s restart delay, are between them.
- Schedule: C depends on A and B. A has an `onSuccess` hook of 5 s. A succeeds and its hook starts. B succeeds and queues C. A does not block, so C starts with recorded gens {A:0, B:1}.
  The hook ends, A's gen becomes 1 and A queues C. 1 > 0 is "fresh", so the main loop cancels C and runs it again.
- Evidence: `gobra/schedule/schedule.go:48` `s.runs == 1` fails (the same assertion before A's second event holds); `gobra/sched/sched.go:138`. Control: `fixed.succeed` verifies.

### 2. A dropped event is recorded as a run, so a later update is lost (run.go:376 before 381-383)
- Expected: `record` stores the gens "of a run that the main loop starts" (dispatch.go:29).
- Observed: gens are recorded first. If the phase is `waiting` or `starting`, no run starts.
- Schedule: C is a service that is `starting`, with parents A and B. Both parents finish a new run. A's child event is recorded and dropped. C becomes `running`. B's event has the same gens, so it is "not fresh". C keeps running with old inputs.
- Evidence: `gobra/schedule/schedule.go:59`, `gobra/sched/sched.go:156`. Control: `fixed.handleEvent` verifies.
- Related, reading only: watch and restart events are also dropped, not postponed, while the task is `starting`. A file change in that time is lost.

### 3. A task whose probe fails is never restarted (run.go:477-496, 556-559)
- Expected: "A probe to check if the task is alive, it will be restarted if not" (types/task.go:47).
- Observed: the callback sets `failed` and calls `cancel()`. `p.Run` returns, line 556 sees a cancelled context, sets `cancelled` and returns without `restart()`.
- Input: a service with policy `Always` and `livenessProbe: tcp://localhost:8080?failureThreshold=1&period=1s` that stops listening. It is stopped and stays down, and kit keeps running.
- Same cause, second schedule: the process exits with an error, and the probe reaches its threshold in the 3 s of `restart()`. `cancel()` makes `restart` take its `ctx.Done()` branch, so the restart is lost.
- Evidence: `gobra/sched/sched.go:78` and `:96`.

### 4. A service with a readiness probe and no ports releases its children at once (run.go:498-504)
- Expected: children wait until the readiness probe succeeds.
- Observed: only `t.Ports != nil` is tested. Without ports the phase becomes `running` and children are queued. When the probe succeeds, `queueChildren` runs again with a new gen, so children are restarted.
- Input: `db: {sh: ./db, readinessProbe: "http://localhost:9000/ready"}` and `app: {dependencies: [db], sh: ./app}`.
- Evidence: `gobra/sched/sched.go:106`. Control: `fixed.startService` verifies.

### 5. A probe failure does not give a failed exit (run.go:479, 557, 259-279)
- Expected: a task that failed its probe with policy `Never` makes `RunSubgraph` return an error, and the graph `onFailure` hook runs.
- Observed: `failed` is overwritten by `cancelled`. The final loop finds no failure, returns nil and gives `failed=false` to `hook.ForGraph`.
- Input: the task of finding 3 with `restartPolicy: Never`.
- Evidence: `gobra/sched/sched.go:87`.

### 6. The group leader gets SIGKILL at once, not SIGTERM and a grace period (proc/host.go:35, 57-62)
- Expected: SIGTERM, then `terminationGracePeriodSeconds`, then SIGKILL, as `stop` is written.
- Observed: `exec.CommandContext` sets `cmd.Cancel` to `cmd.Process.Kill()`, and `host.go` does not replace it. When ctx is done, the exec watcher and `h.stop` race. The leader can be killed before, or just after, SIGTERM.
- Input: `sh: "trap 'cleanup' TERM; ..."` with a grace period of 30 s, then Ctrl-C or a re-run. The cleanup does not finish.
- Second effect, reading only: `cmd.Wait` returns early, so kit can exit while `stop` sleeps. The final group SIGKILL is then never sent, and children that ignore SIGTERM stay alive.
- Evidence: `gobra/host/host.go:37`. The kill is an assumed stub contract, taken from `CommandContext` in the installed Go source. Control: `onCtxDoneFixed` verifies.

### 7. A target write discards a pending source change (run.go:161-171, 177-184)
- Expected: a source change causes a re-run. Only the task's own output is ignored.
- Observed: each event stops the shared debounce timer first. `IsTarget` is tested later, in the new timer's callback.
- Schedule: `src` and target `src/out.js` are in the same watched directory. `src/a.js` is written, and less than 100 ms later `src/out.js` is written. The first timer is stopped, the second returns, and there is no re-run.
- Evidence: `gobra/sched/sched.go:197`. Control: `fixed.debounce` verifies.

### 8. A stalled `starting` service counts as ready (task_node.go:53-63; verified/phase/phase.go:10; run.go:306)
- Expected: a stall does not change if dependants may start.
- Observed: `starting` blocks children, but `stalled` does not block for a service, although the service never became ready.
- Schedule: service S with ports is silent and not ready for 30 s, so it becomes `stalled`. A watched file of its child changes: the child starts. The poison-pill check also reports S as running, and with a policy that is not `Always` kit exits.
- Evidence: `gobra/node/node.go:70`. For jobs the same property (line 69) is proved.

### 9. A task that starts late is never marked stalled (run.go:213-222, 530)
- Expected: a stall is reported after `stalledTimeout` without output from a running task.
- Observed: each timer is armed once, when kit starts, and re-armed only by output. If it fires while the task is `pending`, nothing arms it again.
- Input: A runs for 40 s. B depends on A and hangs without output. B is never `stalled`. If A runs for 29 s, B is marked stalled after about 1 s.
- Evidence: `gobra/sched/sched.go:169`.

### 10. An interrupt marks a task that waits for a semaphore as failed (run.go:466-469)
- Expected: an interrupt is not a failure, and no graph hook runs (verified/hook/hook.go:18).
- Observed: `Acquire` returns `context canceled` and the phase becomes `failed`.
- Input: two tasks share a semaphore with one seat. Press Ctrl-C while the second waits. Kit returns `failed tasks: [...]` and runs `onFailure`.
- Evidence: `gobra/sched/sched.go:120`.

### 11. With policy `Always`, a job queues its children after its own restart event (run.go:577-580)
- Expected: children are queued when the job succeeds.
- Observed: `restart()` waits 3 s and sends the node's own event. Only then are children queued. If the new run sets `waiting` or `running` before the main loop handles the child event, the job blocks the child and the event is dropped. This can repeat in each cycle.
- Input: `a: {sh: "true", restartPolicy: Always}` and `b: {dependencies: [a]}`. B is at least 3 s late, and can be missed.
- Evidence: `gobra/sched/sched.go:148`. Control: `fixed.succeed` verifies. That the event is dropped depends on goroutine timing, and Gobra did not check that part.

### 12. Shutdown hangs while a Kubernetes resource is deleted (proc/kubernetes.go:242-248)
- Expected: the wait loop ends when ctx is cancelled.
- Observed: only `IsNotFound` ends the loop. After cancellation `Get` returns a context error, so the loop has no end and `wg.Wait()` (run.go:249) blocks. Any other permanent error has the same effect.
- Input: a changed manifest for an object with a finalizer, then Ctrl-C.
- Evidence: `gobra/k8s/k8s.go:26` termination fails. Also, `waitDeletedNeverReturns` with `ensures false` is **proved**: the code after the loop is unreachable. This assumes the stub contract that a cancelled `Get` is not NotFound.

### 13. TCP probes leak connections (probe.go:27)
- Expected: each probe closes its connection.
- Observed: the connection from `net.Dial` is discarded.
- Input: any service with ports, because the default readiness probe is TCP. One connection is opened every 5 s. The garbage collector may close some later, which nothing guarantees.
- Evidence: `gobra/probe/probe.go:31`. Control: with a closing dial that invariant holds in `gobra/probe2/probe2.go`.

### 14. A probe with no action crashes kit (probe.go:42; types/probe.go:27, types/task.go:17)
- Expected: a configuration error from `Validate`.
- Observed: `panic` in a goroutine, which ends the process and leaves the host processes running in their own groups.
- Input: `readinessProbe: {initialDelaySeconds: 5}`.
- Evidence: `gobra/probe2/probe2.go:40`, the panic branch is reachable. That no validation prevents it is from reading.

### 15. An integer port is truncated (types/ports.go:33)
- Expected: an error for a value outside 0 to 65535.
- Observed: `uint16(i)`. `ports: 70000` becomes 4464 and `ports: -1` becomes 65535.
- Evidence: `gobra/ports/ports.go:22`, **only with `--overflow`**. Without that flag Gobra accepted the wrong contract. Control: `fromIntChecked` verifies.

### 16. The printed URL has port 0 (run.go:334)
- Expected: the port that the task uses. Observed: `port.HostPort`, not `GetHostPort()`.
- Input: `ports: 8080` prints `http://localhost:0`.
- Evidence: `gobra/ports/ports.go:34`.

### 17. More defects with a tool result
- **`/events` hangs with more than 100 tasks** (server.go:78-88). The state is sent to a channel of capacity 100 before any receiver exists. Input: 101 tasks; the handler blocks for ever and the UI gets nothing. Evidence: `gobra/server/server.go:14`.
- **Panic on a Deployment without `matchLabels` or template labels** (kubernetes.go:192, 203). `NestedMap` returns a nil map, and the write panics. Input: a Deployment whose selector has only `matchExpressions`. Evidence: `gobra/k8s/k8s.go:12`, with a stub contract for `NestedMap`.
- **A changed file in a watched directory can be skipped** (types/task.go:179-187). `Skip` uses the ModTime of the directory, but run.go:127-142 watches it recursively. Input: `watch: src`, `targets: out`; edit `src/a.go` in place. The watcher sends a re-run and `Skip` returns true. Evidence: `gobra/skip/skip.go:52`. The rest of `Skip` is proved for plain files.

### 18. Design question, not counted as a defect
A requested service with `restartPolicy: Never` or `OnFailure` is "complete" as soon as it is `running` (run.go:306-326), so kit cancels everything and exits. `gobra/sched/sched.go:177` shows the exit with a running service.
The code may intend this. (Found by reading, confirmed by tool.)

## Hypotheses (all "reading only"; no tool result)

Scheduler and server
- A second probe success after a short failure calls `queueChildren` again and restarts the children although the service did not restart (probe.go:53, run.go:487-489).
- A probe request in flight when its run is cancelled still calls the callback. It can set `running` or `failed` on a later run (probe.go:21-57).
- `http.Get` in the probe has no timeout, so a server that accepts and does not answer never fails its probe (probe.go:30).
- `mu.Lock()` for a task mutex ignores ctx, so a cancelled task waits for the holder (run.go:457).
- `watcher.Errors` is never read. In fsnotify v1.9.0 it is unbuffered, so the first error (for example a queue overflow) stops file watching (run.go:155-186).
- `server.Shutdown(ctx)` gets a context that is already done, so open requests are not awaited (server.go:170).
- If the port is in use, `ListenAndServe` fails and `panic` ends kit; host processes stay alive (server.go:177).
- A status update between the snapshot and `streams.Store` is not sent to that client (server.go:81-89).
- `/logs` sends a line that is only partly written as two events (server.go:126-135).

Process handling
- The container stop goroutine finds its container by name. After `restart()` it can stop the container of the new run (container.go:190-195, 266).
- The container hash covers only the task. Changes of the workflow `env`, of an envfile's content or of the Dockerfile directory reuse the old container (container.go:46, 65, 78).
- `stdcopy` cannot read the raw stream of a container with `tty: true` (container.go:206).
- `imagePullPolicy: IfNotPresent` pulls always (container.go:97).
- An empty YAML document, for example after a final `---`, makes the task fail (kubernetes.go:139-155).
- `user` is ignored for host tasks (host.go).

Configuration
- The comment in types/task.go:37 names the types "service" and "job", but the constants are `Service` and `Job`, and nothing validates the value. With `type: service` the default policy is `Never`. With `type: job` a running job does not block its children (phase.Blocked gets `isJob=false`).
- `restartPolicy` is not validated: `never` acts as "restart on failure".
- `semaphores: {x: 0}` makes each task that uses `x` wait for ever.
- `ports: null` adds a port 0 and so makes the task a service; `dependencies: null` and `args: ""` are errors (ports.go:31-34, strings.go:24-33).
- `period=500ms` in a probe URL becomes 0 and then the default of 5 s; invalid numbers are ignored silently (types/probe.go:80-87).
- An absolute `envfile`, `watch` or `targets` path is joined to `workingDir` (envfile.go:16, task.go:180).

## What Gobra proved

| Copy | Result |
|---|---|
| `envvar` (IndexEq) | full contract: first `=`, or -1; terminates |
| `hook` (ForTask, ForGraph) | full contract |
| `node` (Blocked, markStalled, unstall) | phase contracts, without the locks |
| `locks` (setStatus, markStalled, nextGen) | no data race, with `sync.Mutex` for `RWMutex` |
| `dispatch` (fresh) | true if and only if there was no run or a parent gen is greater; `record` not covered |
| `envstr` (EnvVar.Unstring) | slices in bounds, lengths correct |
| `skip` (Skip) | correct for plain files |
| `dag` (NewDAG, AddNode) | memory safety, with Node = bool |

## What Gobra could not handle

- **Original files.** 15 were tried unchanged and none verified. Causes:
  - missing imports (`context`, `os`, `io`, `log`, `bufio`, `encoding/json`, `runtime`, `path/filepath`, third-party): run, probe, task_node, log_writer, task, env_vars, port, key_sema;
  - generics: dag, and server because of `DAG[*TaskNode]`;
  - an embedded imported struct, `types.Task`: host, kubernetes;
  - no `sync.Map` in the stub: key_lock. spec.go was given alone, so its sibling types were unknown.
  - `dispatch.go` was the only one that reached the verifier. Its 2 errors are missing permissions (no annotations), not defects.
- **Standard library stubs.** No `sync.RWMutex` and no `fmt.Errorf`. The `strings.Split` stub does not promise a non-empty result, so `parts[0]` in `Port.Unstring` is a **false alarm** (`gobra/unstring`).
- **Contracts on a map of maps.** `d[task]` cannot be compared in a contract, so `fresh` takes the inner map as an argument and `record` was dropped.
- **Return from a `range` over a map** loses part of the read permission. The postcondition of `fresh` therefore gives back only a wildcard permission.
- **Concurrency.** The main loop, `select`, timers and shutdown were not verified. Deadlock freedom was not examined.
- **Not covered:** `findCycle` and `Subgraph` (recursive closures), JSON decoding, the container code, and the HTTP handlers other than the send loop of `/events`.
- Gobra reports only the first failure in a function. The probe leak hid the reachable panic until the second copy.

## Commands

All from this directory or `gobra/`, with `PATH=/opt/vb3-tools/bin:$PATH`. Each `run.sh P` runs `gobra -g out -i P/P.go`. Logs of the last run are in `gobra/out/`.

    cat TASK.md; ls -laR .; cat /opt/vb3-tools/README.md; ls /opt/vb3-tools; date
    cat, sed and awk on the files in internal/
    ls -R and cat in /opt/vb3-tools/smoke/gobra; find in /opt/vb3-tools/gobra and src; cat /opt/vb3-tools/bin/gobra
    which go; nproc; free -g; unzip -l /opt/vb3-tools/gobra/gobra.jar
    sed on $(go env GOROOT)/src/os/exec/exec.go (Command, CommandContext)
    gobra -g out -i F.go   for envvar hook node ports dispatch (5 runs, direct)
    ./run.sh node ports dispatch sched probe host
    ./run.sh k8s server dag
    ./run.sh node dispatch probe2 host k8s fixed skip
    ./run.sh --overflow ports
    ./run.sh dispatch host locks unstring envstr
    timeout 60 gobra -g out -i ../internal/F.go   for F = dag dispatch task_node probe run server log_writer
        proc/host proc/kubernetes types/task types/env_vars types/spec util/key_lock util/key_sema types/port
    ./run.sh dispatch locks unstring schedule
    ./run.sh dispatch
    go env GOROOT GOMODCACHE; grep and sed on fsnotify v1.9.0, x/sync semaphore, net/http/server.go, encoding/json/decode.go
    git status --short; mkdir, rmdir, rm, chmod, sed -i and python3 edits inside gobra/; gofmt -l on gobra/; date
