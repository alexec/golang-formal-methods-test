# Audit of internal/ with Goose + Perennial

Tool: Goose and proofgen from Perennial 5aeb94c, Lean 4.37.0. Translated code and proofs are in `goosecheck/`.
Time used: about 16 of 30 minutes. About 7 of these were lost to one unwanted library build (see "Deviation").

## Main result about the technique

**No defect was first revealed by the tool.** I found all of them by reading the source, then wrote specifications for the ones the tool could express.
Four findings (1 to 4) are "found by reading, confirmed by tool". In three of these, part of the evidence is a hand-written port or an abstract state, not the production function; each finding says which.
Everything else is "reading only". No kit code was executed, so "confirmed" below means "follows directly from the source", not "reproduced".

## A. Confirmed findings, with tool evidence

### 1. A child of two parents can start twice for one round
- Where: `internal/run.go:368-376` reads the gens; `run.go:564-580` sets "succeeded" long before `queueChildren` calls `nextGen` (`run.go:436`); `dispatch.go:16`.
- Expected: a child of parents a and b, which each finish once, runs once (this is the purpose stated in `dispatch.go:12-15`).
- Schedule: b sets "succeeded" and starts its `onSuccess` hook (`run.go:568`), which takes 5 s. During the hook, a finishes and queues the child. b no longer blocks but still has gen 0, so the child starts and `{a:1, b:0}` is recorded. The hook ends, b gets gen 1 and queues the child. 1 > 0, so the event is "fresh": the main loop cancels the running child and starts it again. `restartPolicy: Always` on b gives the same window (3 s), and without either there is a small race window.
- Evidence: `Kit/Proof/Dispatch.lean`. `wp_fresh` proves, for the verbatim `dispatch.go` code, that `fresh` is true exactly when a parent gen is greater than the recorded gen. `double_start` proves that the state above satisfies that condition. That the state is reachable in `run.go` is from reading, not from the proof.
- Class: **found by reading, confirmed by tool** (the `fresh` step only).

### 2. A stalled service that is not ready no longer blocks its children
- Where: `internal/task_node.go:53-63` and `:128`; `internal/verified/phase/phase.go:10`; also `run.go:306-309`.
- Expected: a service blocks its children until it is ready. Observed: `markStalled` changes "starting" to "stalled", and `Blocked("stalled", service)` is false.
- Input: child depends on service S (`ports: 8080`, silent, ready after 60 s) and on job J (ends after 40 s). At 30 s S becomes "stalled". At 40 s the event from J starts the child although port 8080 is closed. The main loop also reports "all requested tasks are running" for S.
- Evidence: `Kit/Proof/Phase.lean` proves the full behaviour of the verbatim `Blocked`. `Kit/Proof/Status.lean` proves that "starting" blocks and that it does not after `MarkStalled` (a port, without lock and message). The intended specification in `attempts/Stall.lean` fails with `cannot apply Φ #true to Φ #false`.
- Class: **found by reading, confirmed by tool**.

### 3. A write to a target hides a source change made just before it
- Where: `internal/run.go:161-170` and `:177-184`. The `IsTarget` test is inside the debounce callback, so a target event first replaces the timer of a source event.
- Expected: a source change always queues a re-run. Observed: it is lost.
- Input: `watch: .`, `targets: out`. Write `main.go` at t=0 and `out` at t=50 ms. The timer for `main.go` is stopped, the timer for `out` fires at 150 ms and returns. No re-run. A build that is writing its target while the user saves a source hits this.
- Evidence: `Kit/Proof/Probe.lean`, `wp_Debounce`: the result depends only on the second event. The intended specification in `attempts/Debounce.lean` fails in exactly one case, source then target. `Debounce` is a sequential port; time and the timer are not modelled.
- Class: **found by reading, confirmed by tool** (on the port).

### 4. One failed readiness poll restarts all the children
- Where: `internal/probe.go:45-57` with `run.go:486-489`.
- Expected: `types/probe.go:21` says success counts "after having failed", and failure needs `failureThreshold` (20) polls. Observed: one failed poll sets `successes` to 0, so the next good poll reaches the threshold again. The callback runs `queueChildren` again, the gen goes up, and running children are cancelled and restarted.
- Input: default probe, poll results ok, fail, ok.
- Evidence: `wp_Step` and `wp_Blip_default` in `Kit/Proof/Probe.lean`: with thresholds 1 and 20 this sequence gives callback(true) twice. `Step` is a port of lines 45-57.
- Class: **found by reading, confirmed by tool** (on the port).

## B. Confirmed findings, reading only

All of these are **reading only**.

### Scheduling and lifecycle
5. **A failed probe never restarts the service** (`run.go:477-481`, `490-493`, `556-558`). The callback sets "failed" and cancels the run context. `p.Run` then returns, the code sees `context.Canceled`, overwrites "failed" with "cancelled" and returns before the restart. Input: a service with `livenessProbe` whose server stops answering while its process stays alive. Expected: restart (`types/task.go:47`). Observed: it stays "cancelled", kit does not exit, no `onFailure` hook runs, and a later Ctrl-C exits without an error.
6. **A probe can also cancel a pending restart** (`run.go:510-518`). The run context stays live during the 3 s wait, so the probe continues. Input: liveness probe with `periodSeconds: 1, failureThreshold: 1`, and a process that crashes. The probe fails within 3 s and cancels the context, and `restart` returns without queueing the task.
7. **A readiness probe is ignored when there are no ports** (`run.go:499-503`). Input: a service with `readinessProbe: http://localhost:8080/ready` and no `ports`. It is "running" at once and its children start; when the probe passes, the children are queued again and restarted.
8. **A change during "starting" is lost** (`run.go:376` before `:381`). Input: child service C is "starting" (process already started) and its parent re-runs, or a watched file of C changes. The event is dropped. For a parent event the new gen is already recorded, so C keeps the old input.
9. **Children of a `restartPolicy: Always` job wait and can be skipped** (`run.go:577-580`). `restart()` runs before `queueChildren()`. Children start 3 s late, and the restart event is in the queue before the child events. If the new run sets "waiting" before the main loop handles a child event, the child is blocked.
10. **Shutdown while a task waits for a semaphore is reported as a failure** (`run.go:466-468`). Input: two tasks with `semaphore: s`, one seat, then Ctrl-C. `Acquire` returns the context error and the phase becomes "failed". Kit returns "failed tasks" and runs the graph `onFailure` hook. Expected: "cancelled" and no hook.
11. **The stall timer runs from kit's start, not from the task's start** (`run.go:213-222`, reset only on output at `:530`). Input: a task that starts at 31 s and then hangs silently is never "stalled". A task that starts at 29 s is "stalled" after 1 s.
12. **A service with `restartPolicy: Never` or `OnFailure` is stopped when it starts** (`run.go:306-316`). A running service is "complete" and is removed from `pendingTasks`, so kit exits. Input: only `{type: Service, sh: "sleep 100", restartPolicy: OnFailure}`. This could be intended for `Never`; it makes `OnFailure` useless for a service.

### Process handling
13. **The termination grace period does not apply to the main process** (`proc/host.go:35`). `exec.CommandContext` sends SIGKILL when the context ends (Go 1.26.11 `os/exec/exec.go:490`: `cmd.Process.Kill()`), and `cmd.Cancel` is not replaced. Input: `sh: "trap 'cleanup' TERM; ..."`, `terminationGracePeriodSeconds: 30`. SIGTERM from `stop` races with SIGKILL, and cleanup is cut off.
14. **Child processes can survive kit** (`proc/host.go:57-63`). `Run` returns when the leader exits and does not wait for `stop`, which sleeps for the grace period before SIGKILL. Input: a shell with a child that ignores SIGTERM, then Ctrl-C. Kit exits first and the child stays. On a re-run, the old child can still hold the port.
15. **A job with exit code 0 can be "failed"** (`proc/host.go:39`). `WaitDelay` also applies after a normal exit. Input: `sh: "sleep 60 &"`. The child holds stdout, and after 3 s `Wait` returns `ErrWaitDelay`.
16. **`log: /dev/null` fails a task that prints** (`run.go:538-543`; the value is documented at `types/task.go:41`). `file.Sync()` on /dev/null returns EINVAL (I checked `fsync` on this machine), so the writer returns an error and `cmd.Wait` returns it.
17. **Last output line without a newline is not shown** (`log_writer.go:25-32`). No flush at the end. Input: `printf hello`. The log file does have it.
18. **HTTP probes have no timeout** (`probe.go:30`). A server that accepts and never answers blocks the probe loop, so liveness never fails. `net.Dial` connections (`probe.go:27`) are never closed explicitly.
19. **Container with `tty: true`** (`proc/container.go:166`, `:206`). TTY logs are not multiplexed, but `stdcopy.StdCopy` needs the multiplexed format. The output is lost.
20. **Changes to workflow env or volumes do not recreate a container** (`proc/container.go:46-47`, `:65`). The hash covers only the task. A changed build directory is also ignored while the container exists (`:78-79`).
21. **Kubernetes wait loop ignores cancellation** (`proc/kubernetes.go:242-248`). After the context ends, `Get` never returns NotFound, so the loop never ends and shutdown hangs in `wg.Wait()`. Input: Ctrl-C while an object with a finalizer is being deleted.
22. **Kubernetes nil map panic** (`proc/kubernetes.go:188-203`). A Deployment with only `matchExpressions`, or with no template labels, gives a nil map; the assignment panics and ends kit.

### Configuration
23. **Edits inside a watched directory are skipped when there are targets** (`types/task.go:178-187`). `Skip` uses the time of the directory, which does not change when a file in it is edited. Input: `watch: src`, `targets: out`, edit `src/a.go`. The watcher queues the task, and `Skip` returns true.
24. **`ports: 70000` becomes port 4464** (`types/ports.go:31-33`). There is no range check, although the string form has one. `wp_PortOfInt` proves only the modulo-65536 conversion, which is ordinary Go semantics, so this stays "reading only".
25. **`ports: 8080` is shown as `http://localhost:0`** (`run.go:334`). It prints `HostPort`, which is 0 in this form, not `GetHostPort()`.
26. **Lower-case `type: service` and `type: job` are accepted but wrong** (`types/task_type.go:6`, `types/task.go:37`, `:214`). The field comment gives these spellings, the constants are "Service" and "Job", and `Validate` does not check. `service` is run as a job, so its children wait for it to exit. A running `job` does not block its children.
27. **An empty `ports:` makes a service on port 0** (`types/ports.go:31-34`). JSON `null` decodes into an int without an error, so a port 0 is appended.
28. **`envfile: .env` is rejected** (`types/envfile.go:10`). `type Envfile Strings` does not inherit `UnmarshalJSON`, so only a list works. The comments show the scalar form only as an example, so the intent is less certain.
29. **Text after the first line of a string list is ignored** (`types/strings.go:28-30`). One `csv` record is read. Input: `dependencies: "a\nb"` gives only `a`.

### Server
30. **`/events` blocks for more than 100 tasks** (`server.go:78-88`). The handler fills a channel of size 100 before it reads from it.
31. **`/events` can lose a status change** (`server.go:81-89`). A change between the snapshot of a node and `streams.Store` is in neither, so the page keeps the old phase until the next change.

## C. Hypotheses, not confirmed

- An old container's `stop` goroutine finds the container by name (`proc/container.go:190-195`, `:266`). After a natural exit and a restart it could stop the new run. Needs a Docker daemon to check. Reading only.
- An in-flight readiness poll can finish after its run ended and set "running" over "failed" or "cancelled" (`probe.go:22-54`). Reading only.
- `watcher.Errors` is never read (`run.go:155-186`). fsnotify sends on it, so one queue overflow could stop file watching for that task. Reading only.
- `wg.Add(1)` in `StartServer` (`server.go:166`) can race with `wg.Wait()` on a very early shutdown. Reading only.

## D. What was proved correct

- `verified/hook`: `ForTask` and `ForGraph` match their comments for all inputs.
- `verified/envvar`: `IndexEq` returns the first `=`, or -1 if there is none.
- `verified/phase`: `Blocked` matches its comment. The comment itself is wrong for a service that stalled while starting (finding 2).
- `dispatch.go`: `fresh` matches its comment. The defect is in when `run.go` changes the gens (finding 1).

Each of these is about verbatim code (`dispatch.go` only has a different package name). `#print axioms` shows only `propext`, `Classical.choice` and `Quot.sound`.

## E. What the tool could not handle, and why

- **`run.go`, `server.go`, `proc/`, `types/`**: Goose translated all four packages without an error (13,512 lines of Lean, in `goosecheck/Real`). I did not compile or prove this output. It imports models of Docker, Kubernetes, fsnotify, `os/exec` and `encoding/json` that I would first have to translate and specify. So a translation without errors is not evidence of correctness.
- **Liveness and timing**: the logic is for partial correctness. It does not show deadlocks, lost events, tasks that never restart, or timer behaviour. This excludes findings 5, 6, 8, 11, 18, 21 and 30 as proof targets.
- **It does not search**: there is no counterexample or schedule. A failed proof shows the open goal only for a specification that already expresses the right question.
- **External behaviour**: signals, process groups, fsync, file times, and the Docker and Kubernetes APIs are outside the model.

## F. Deviation from the task rules

One proof file imported `Perennial.Proof.strings`, which was not built. `lake build` then compiled Perennial modules inside `/opt/vb3-tools/src/perennial/.lake/build` for 400 s, until the timeout stopped it. This wrote about 350 `.olean` files (and their companion files) **outside this directory**. I did not delete them, because the directory is shared. They are normal build output, but other trials that use this directory can now start with more modules already built. The import was removed and no result depends on it.

The first Goose run also used `GOFLAGS=-mod=mod`; `go.mod`, `go.sum` and the files in `internal/` are unchanged (checked by modification time).

## G. Commands

Environment for the tool commands: `TMPDIR=goosecheck/tmp GOCACHE=goosecheck/tmp/gocache GOPROXY=off GOTOOLCHAIN=local ELAN_HOME=/opt/vb3-tools/lean/elan LEAN_NUM_THREADS=2`, with Go 1.26.11, elan and `/opt/vb3-tools/bin` on `PATH`.

Reading:

    cat TASK.md; ls -laR .; cat /opt/vb3-tools/README.md; ls -R internal/verified; date
    cat -n on every .go file under internal/ (except color.go), some through sed -n
    in /opt/vb3-tools/smoke/goose: find, cat, tail, ls
    in /opt/vb3-tools/src/perennial: ls, wc, sed, head, cat, grep on docs/, Perennial/Golang and Perennial/Proof
    grep -n in $GOROOT/src/os/exec/exec.go and in fsnotify backend_inotify.go (module cache); go env GOMODCACHE

Translation (in goosecheck/, p = phase hook envvar dispatch probe status):

    mkdir, cp and sed to make the project and the verbatim copies; cat > for the ports probe/ and status/
    goose    -lean-root kitcheck=Kit -out Kit/Code -configdir Kit/Code -dir . ./$p
    proofgen -lean-root kitcheck=Kit -out Kit/GeneratedProof -configdir Kit/Code -dir . ./$p
    # in this directory, for ./internal/util ./internal/types ./internal/proc ./internal
    goose -lean-root github.com/kitproj/kit=Real -out goosecheck/Real/Code -configdir goosecheck/Real/Code -dir . $pkg
    find, wc -l, grep, sed and cat on the generated files; git status --short . (not a repository)

Proofs (python3 scripts and sed edited the .lean files between runs; the first runs failed on proof errors):

    lake build Kit.Proof.{Hook,Probe,Phase,Status,Dispatch,Envvar}     # also through run.sh; all six pass at the end
    lake build Kit.GeneratedProof.kitcheck.envvar
    lake env lean Kit/Proof/Dispatch.lean
    lake env lean Kit/Proof/Envvar.lean
    lake env lean attempts/Debounce.lean      # intended specification, fails
    lake env lean attempts/Stall.lean         # intended specification, fails
    lake env lean attempts/Axioms.lean

Checks and cleaning:

    python3 -c "... os.fsync(/dev/null) ..."       # [Errno 22] Invalid argument
    ps -eo pid,ppid,etimes,args | grep lean        # nothing left after the timeout
    ls and find in /opt/vb3-tools/src/perennial/.lake/build    # what the unwanted build wrote
    rm -rf goosecheck/tmp/*                        # my own caches
    find . -newer TASK.md; ls -la; stat go.mod go.sum          # production files unchanged

