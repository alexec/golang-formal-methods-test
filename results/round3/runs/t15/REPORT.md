# Audit of `internal/` with TLA+ / TLC

## Method and strength of evidence

No Go code was run. I read the code, wrote small TLA+ models of the relevant fragments, and checked them with TLC.
Every model has a constant `Fix`: `FALSE` transcribes the code, `TRUE` is a control with the smallest change that should
remove the defect. There are 36 properties. All 36 controls pass. 34 code variants are violated; the other two
(`Dispatch-Runs`, `Outcome-Handled-exitAlways`) are baselines that are meant to hold, and do.

- Summary: `tla/SUMMARY.txt`. Counterexample traces: `tla/out/<name>-FALSE.txt`. Rerun: `tla/run.sh`.
- "Confirmed" means: the source has the modelled steps and TLC gives a counterexample. It does **not** mean that the
  failure was reproduced in the running program. The models are hand-made abstractions of fragments, not of the whole engine.
- The `Config` model (findings 7, 10, 13, 18, 27-29) only evaluates a transcribed function over small inputs. There the real evidence
  is the source line; TLC adds a mechanical check of the example.
- Library behaviour (os/exec, net/http, encoding/csv, Docker, Kubernetes client) is modelled from its documented behaviour.
  I read the source only for fsnotify's `sendError` and Docker's `StdCopy`.

## Confirmed findings

### High

**1. A probe failure is turned into "cancelled": no restart, no failure exit, no onFailure hook**
`internal/run.go:477-496, 554-559` (doc: `types/task.go:47`, "it will be restarted if not")
- Expected: a failed liveness/readiness probe restarts the task, or with `restartPolicy: Never` makes kit fail.
- Observed: the callback sets `failed`, then calls `cancel()`. `p.Run` returns, `ctx.Err()` is `Canceled`, so line 557 overwrites the
  phase with `cancelled` and returns before the hook and `restart()`.
- Input: a service with `livenessProbe: tcp://localhost:8080?failureThreshold=1`; the port closes while the process lives.
  With `Always` it stays dead. With `Never`, either the main loop reads the phase too late and kit never exits,
  or it reads `failed` in time and cancels, but the phase is `cancelled` at line 258, so kit returns nil (success).
- Evidence: `Outcome-Handled-probeAlways`, `Outcome-Handled-probeNever`, `Outcome-HookRuns-probeNever` (last one shows the exit case).

**2. A child with two parents can still run twice**
`internal/run.go:435-443, 561-580` with `internal/dispatch.go:16-27`
- Expected: one run of C after P1 and P2 both succeed (the stated purpose of `fresh`).
- Observed: the phase becomes `succeeded` before `nextGen()`; the onSuccess hook runs in between, so the window can last seconds.
- Schedule: P1 succeeds, gen 1, queues C. P2 sets `succeeded` (gen still 0, hook running). The main loop handles P1's event: no parent
  blocks, C starts with gens {1,0}. P2 increments and queues C: {1,1} is fresh, so the running C is cancelled and run again.
- Evidence: `Dispatch-OneRun`, 9-state trace. The control, which increments gen together with the phase, passes.

**3. A service with a readiness probe but no `ports` is ready at once**
`internal/run.go:498-504`
- Expected: children wait for the readiness probe. Observed: the test is `t.Ports != nil`, so the phase is `running` ("no ports to expose") and the children
  are queued before the first probe. When the probe succeeds, the children are queued again and restarted.
- Input: `db: {command: ..., readinessProbe: "tcp://localhost:5432"}`, `migrate: {dependencies: db}`.
- Evidence: `Ready-ReleasedOnlyWhenUp-noPorts` (violated in the initial state).

**4. One transient readiness error restarts all children**
`internal/probe.go:45-57`, `internal/run.go:486-489`
- Expected: a ready service stays ready until `failureThreshold` (default 20) consecutive failures.
- Observed: one failure resets `successes` to 0; the next success makes it equal to the threshold again, so `callback(true)` fires, gen grows and
  the children are cancelled and rerun.
- Schedule: probe results ok, error, ok. Evidence: `Ready-ReleasedOnce-ports`.

**5. The termination grace period is not given to host processes**
`internal/proc/host.go:35-39, 57-62`
- Expected: SIGTERM, then SIGKILL after `terminationGracePeriodSeconds` (default 3).
- Observed: `exec.CommandContext` without `cmd.Cancel` uses the default, `Process.Kill`, immediately when the context ends. `WaitDelay` does not delay that kill.
  The SIGTERM from `stop` races with it.
- Input: `sh: trap 'cleanup' TERM; ...` and Ctrl-C or a watched-file rerun: the cleanup is cut off or never starts.
- Evidence: `HostStop-GraceHonoured`.

**6. Children of a host process can outlive kit**
`internal/proc/host.go:57-63, 75-77`
- Expected: the whole process group is dead when kit has shut down. Observed: `stop` is a detached goroutine that `Run` does not join. `Run` returns when the leader is reaped;
  kit can then exit during the `time.Sleep`, and the group SIGKILL is never sent. On a rerun, the old child overlaps the new run in the same way.
- Input: `sh: (trap '' TERM; exec sleep 1000) >/dev/null 2>&1 & wait`, then Ctrl-C. (If the child keeps the output pipe open, `Wait` lasts about as long as the grace
  period and the two race.) Assumes that the caller exits after `RunSubgraph` returns; the caller is not in this tree.
- Evidence: `HostStop-NoOrphans`.

**7. `Skip` ignores edits inside a watched directory**
`internal/types/task.go:178-201`
- Expected: a task runs if a source is newer than its targets. Observed: only the directory's own mtime is read, and an in-place edit of a file does not change it. The watcher does watch
  the tree, so it triggers a rerun that is then skipped.
- Input: `watch: src`, `targets: bin/app`; mtimes: `src`=1, `bin/app`=2, `src/a.go` edited in place at 3. Result: "skipped", stale binary.
- Evidence: `Config-SkipOnlyIfUpToDate`.

**8. A target write cancels the pending rerun for a source change**
`internal/run.go:161-170, 177-184`
- Expected: events for targets are ignored. Observed: `IsTarget` is tested inside the timer callback, after `debounceTimer.Stop()` has discarded the source event's timer.
- Schedule: source written at 0 ms, target in the same watched tree written at 50 ms; at 150 ms the callback sees a target and returns. The source change is lost.
- Evidence: `Debounce-SourceReruns`.

**9. A service that stalls while starting counts as up**
`internal/task_node.go:53-63`, `internal/verified/phase/phase.go:8-13`, `internal/run.go:306-309`
- Expected: a service that is not ready blocks its children. Observed: `starting` becomes `stalled`, and `stalled` does not block for a service. It also counts as complete in the exit check.
- Schedule: C depends on service A (ports, silent, needs 60 s to be ready) and job B (35 s). A stalls at 30 s, B succeeds at 35 s, C starts although A is not ready.
- Evidence: `Stall-ChildAfterReady`.

**10. Lower-case `type` is accepted and misinterpreted**
`internal/types/task_type.go:6-7`, `types/task.go:37, 214-217`, `internal/task_node.go:129`, `internal/run.go:498`
- Expected: the documented values "service" and "job" work, or are rejected. Observed: only `Service` and `Job` match and `Validate` does not check.
  `type: job` no longer blocks children while it runs; `type: service` takes the job path and gets restart policy `Never`.
- Input: `build: {type: job, sh: ...}` and `test: {dependencies: [build, lint]}`: when `lint` succeeds, `test` starts while `build` is still running.
- Evidence: `Config-RunningJobBlocks`, `Config-ServiceIsService`.

### Medium

**11. An event for a task in `starting` is lost** `internal/run.go:376-383`
- Expected: a change after the process started causes a rerun. Observed: the event is dropped, not deferred. `lastRuns.record` has already run,
  so for a child event the unused parent generation is also marked as used.
- Schedule: the service loads v1 and is `starting`; the file changes to v2; the event is dropped; the service becomes `running` on v1 permanently. `waiting` is harmless, because nothing has been loaded yet.
- Evidence: `StartingDrop-Fresh`.

**12. Failure to create the log file leaves the task dead** `internal/run.go:520-524`
- Expected: normal failure handling. Observed: the phase is `failed`, but there is no hook and no restart. With a policy other than `Never`, kit also does not exit, so it hangs.
  A service without ports has already released its children at line 503.
- Input: a service named `web/api` (default path `logs/web/api.log`; only `logs` is created), or `log: missing/x.log`.
- Evidence: `Outcome-Handled-logAlways`, `Outcome-HookRuns-logNever`.

**13. An existing container is reused with old configuration** `internal/proc/container.go:46-47, 65-79, 178`
- Expected: a configuration change recreates the container. Observed: the hash covers only `Task`. Workflow-level `env`, the contents of any `envfile`, volume host paths and
  the content of a Dockerfile directory are not included. The existing container is started again, and the create conflict is ignored.
- Input: run once with workflow `env: {MODE: x}`, change it to `y`, run again: the container still has `MODE=x`. With `image: ./app`, source edits do not cause a rebuild.
- Evidence: `Config-ReusedContainerHasCurrentEnv` (models the env case; the others follow from the same line).

**14. The stop of an old container run can stop the new run** `internal/proc/container.go:190-195, 256-283`, `internal/run.go:510-518`
- Expected: a run stops only itself. Observed: when a container exits by itself, `restart()` calls `cancel()`, which starts a detached `stop` that looks the container up by *name*. The new run
  starts the same container concurrently.
- Schedule: the old stop lists the container; the new run calls `ContainerStart`; the old stop calls `ContainerStop`. The window is short.
- Evidence: `ContainerRestart-Safe`.

**15. Ctrl-C hangs while a Kubernetes resource is being deleted** `internal/proc/kubernetes.go:242-248`
- Expected: shutdown ends the wait. Observed: the loop ends only on `NotFound`. With a cancelled context every `Get` returns a context error, so the loop never ends and `wg.Wait()` (`run.go:249`) blocks,
  even if the resource is gone. Other permanent errors (for example, forbidden) loop as well.
- Input: change a manifest whose resource has a slow finalizer, then interrupt. Evidence: `K8sDelete-ShutdownEnds`.

**16. Interrupting a task that waits for a semaphore reports a failure** `internal/run.go:466-469`
- Expected: `cancelled`. Observed: `Acquire` returns `context canceled`, the phase becomes `failed`, kit returns "failed tasks" and the workflow's onFailure hook runs.
- Input: `semaphores: {s: 1}`, two long jobs with `semaphore: s`, Ctrl-C. Evidence: `SemaCancel-NoFalseFailure`.

**17. The stall timer measures from kit's start, not the task's start** `internal/run.go:213-222, 530`
- Expected: `stalled` after `stalledTimeout` without output from the running task. Observed: the timer is armed once at startup and re-armed only by output.
- Schedule (30 s): a task that starts at 29 s is stalled after 1 s. A silent task that starts at 31 s is never marked as stalled.
- Evidence: `Stall-NotEarly`, `Stall-NotMissed`.

**18. Integer ports wrap** `internal/types/ports.go:31-34`
- Expected: out-of-range ports are rejected, as the string form does. Observed: `uint16(i)`. Input: `ports: 70000` gives 4464; `-1` gives 65535; `65536` gives 0.
- Evidence: `Config-PortKept`.

**19. Children of a job with `restartPolicy: Always` start late or are missed** `internal/run.go:577-580`
- Expected: children are queued when the job succeeds. Observed: `restart()` first sleeps 3 s and queues the job itself; only then are the children queued. If the new run sets
  `waiting`/`running` before the main loop handles the child event, the job blocks the child and the event is dropped.
- The delay is certain; the loss depends on the schedule. TLC gives a cycle in which the child never runs. Evidence: `AlwaysJob-ChildRuns`.

**20. A stale probe result overwrites the state of the next run** `internal/probe.go:20-58`, `internal/run.go:477-495`
- Expected: results of a cancelled run are discarded. Observed: `ctx` is checked before the probe, not after it, and `http.Get` has neither the context nor a timeout.
- Schedule: an HTTP probe of run 1 is in flight; a watched file replaces run 1; run 2 is `starting`; the old success arrives, sets `running` and queues the children before run 2 is ready.
- Evidence: `StaleProbe-RunningMeansReady`.

**21. A watcher error stops file watching for good** `internal/run.go:155-187`
- Expected: an error is logged and watching continues. Observed: `watcher.Errors` is never read. fsnotify's inotify reader blocks in `sendError` (`backend_inotify.go:177-184, 435` in the pinned version).
- Schedule: a large checkout overflows the inotify queue; no later edit of that task is seen. Evidence: `WatchErr-Delivered`.

**22. Kit can exit before a dependent reruns** `internal/run.go:320-325, 561-580`
- Expected: if P reran, its requested child C reruns before kit reports completion. Observed: the poison pill for P's `succeeded` comes before the child event, and C still has `succeeded` from its earlier run.
- Schedule: requested jobs P, C (depends on P) and L. P and C are done, L runs, a watched file reruns P, L ends, P succeeds: kit exits with "all requested tasks completed"; C used P's old output.
- Evidence: `EarlyExit-NoStaleSuccess`.

### Low

**23. UI event stream blocks with more than 100 tasks** `internal/server.go:78-88`. The initial states go into a channel of capacity 100 before anything reads it.
  Input: 101 tasks, open the UI: `/events` never answers. Evidence: `Events-Connects` (scaled to 4 nodes, capacity 3).

**24. UI can miss a state change on connect** `internal/server.go:81-89`. A change between the snapshot and `streams.Store` is in neither, so a finished task can show as running until its next change.
  Evidence: `Events-Consistent`.

**25. The log view goes silent after a rerun** `internal/server.go:125-154`, `internal/run.go:520`. `os.Create` truncates the file but the open tail keeps its old offset.
  Input: 10 KB of output, rerun with 2 KB: the open view shows none of it. Evidence: `LogTail-AllOutputShown`.

**26. Duplicate Kubernetes log tails / port-forwards** `internal/proc/kubernetes.go:305-311, 345-351`. `Load` then `Store` is not atomic. Two quick pod updates can both start a tail, which duplicates each line.
  Evidence: `K8sTail-OneTail`.

**27. Wrong URL for integer ports** `internal/run.go:334`. It prints `port.HostPort`, not `GetHostPort()`. Input: `ports: 8080` prints `http://localhost:0`. Evidence: `Config-PrintedPort`.

**28. Repeated or trailing spaces create empty arguments** `internal/types/strings.go:28-36`. Input: `command: "echo  hi"` gives `["echo","","hi"]`. `watch: "src "` also adds `""`, that is, the whole working directory.
  Evidence: `Config-NoEmptyArgs`.

**29. The last line without a newline is never logged** `internal/log_writer.go:25-32`. There is no flush at process exit. Input: `sh: printf done`. Evidence: `Config-AllLogged`.

## Hypotheses (from reading only; not modelled, not reproduced)

- `types/envfile.go:10`: `type Envfile Strings` does not inherit `UnmarshalJSON`, so the documented scalar `envfile: .env` should be rejected; only a list works. Follows from Go's type rules; strong.
- `types/port.go:31-35`: `ports: [8080]` (integers in a list) should be rejected, although `ports: 8080` works. Strong.
- `run.go:542`: `file.Sync()` on `/dev/null` (documented for `log`) probably returns EINVAL. The write error would then make a successful task fail.
- `run.go:121-188`: a watched *file* that an editor replaces by rename loses its watch, and Remove/Rename events are ignored.
- `probe.go:27`: the connection from `net.Dial` is never closed, so each successful TCP probe leaks a descriptor until garbage collection.
- `proc/kubernetes.go:188-192, 199-203`: a Deployment that has only `matchExpressions` gives a nil label map; the assignment panics and ends kit.
- `proc/kubernetes.go:139`: an empty YAML document (for example, after a final `---`) is passed to discovery with an empty API version.
- `proc/container.go:166, 206`: with `tty: true` Docker sends a raw stream, but `StdCopy` expects framed data ("Unrecognized input header"), so output is lost.
- `server.go:170`: `Shutdown` gets an already cancelled context, so it does not wait for active requests.
- `server.go:177-179`: a UI port that is in use panics in a goroutine; host processes, which have their own groups, would be left running.
- `proc/host.go:75-77`: the late group SIGKILL also runs after a normal exit; if the group id was reused within the grace period, it hits an unrelated group.
- `types/probe.go:84-87`: sub-second durations (`period=500ms`) truncate to 0 and silently become the default; malformed values are ignored.

## Not covered

Docker and Kubernetes calls beyond the fragments above, `index.html`, terminal titles, data races at the Go memory-model level, and the whole engine as one combined model.
I found no defect in `dag.go`, `util/`, or `verified/hook` and `verified/envvar` by reading; I did not model them.

## Commands run

Working directory is this one (or a subdirectory). `J` = `java -Djava.io.tmpdir=$TMPDIR -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC`.

1. `cat TASK.md`; `ls -laR . | head -100`
2. `date`; `cat -n internal/run.go`
3. `cat -n` in a loop over `dag.go dispatch.go server.go task_node.go probe.go log_writer.go func_writer.go terminal.go color.go util/*.go verified/*/*.go proc/host.go proc/proc.go proc/noop.go`
4. `cat -n` in a loop over `types/*.go`, repeated in two halves because the output was too long
5. `cat -n proc/container.go proc/kubernetes.go`; `cat go.mod | head -30`; `ls /opt/vb2-tools`; `java -version`; repeated as `sed -n 43,400p proc/container.go | cat -n` and `cat -n proc/kubernetes.go`
   (for 4 and 5 the tool harness itself stored the long output outside this directory; I did not open those copies)
6. `date`; `grep -nE '^go |fsnotify' go.mod`; `ls -d` of the fsnotify, client-go and docker directories in `/root/go/pkg/mod`; `grep` for `sendError`/`Errors` in fsnotify; `sed -n 85,130p` and `grep -n` on `proc/container.go`
7. `mkdir -p tla tmp`; heredocs that wrote `tla/*.tla` and `tla/run.sh`; `chmod +x run.sh`; `time ./run.sh` (first run: most models had TLA+ syntax errors of mine)
8. heredoc that wrote `tmp/fix.py`; `python3 -I ../tmp/fix.py` (aligned conjunctions, `~x` to `x=FALSE` in `Init`); `sed -i` on `K8sTail.tla`; `grep -n -A3 "^Init" *.tla`; `./run.sh | grep -v Config`; `date`
9. `sed -i` on `K8sDelete.tla`; `./run.sh > ../tmp/r.txt` (final run); `grep`, `sed`, `awk` on `SUMMARY.txt` and `out/*.txt`; `date`; `ls ..`; `find . -newer TASK.md -type f`
10. `grep` on `out/Config-*.txt`; `grep` for `StdCopy` in the module cache's docker `stdcopy.go`; a leftover no-op `grep` on `/dev/null`
11. `rm -rf tmp`; `find tla -name '*_TTrace_*' -delete`; heredoc that wrote `REPORT.md`; final `ls`, `grep` and `git status` checks

Each `run.sh` pass calls, for all 72 module/property/`Fix` combinations listed in `tla/SUMMARY.txt`:
`J -workers 1 -deadlock -metadir $TMPDIR/<name> -config cfg/<name>.cfg <Module>.tla > out/<name>.txt`
(`-deadlock` turns deadlock checking *off*, because the models end). `TMPDIR` is `./tmp`; `run.sh` recreates it.
