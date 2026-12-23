# Gomela audit of internal/

## Result in short

- **Gomela found no defect in the production code by itself.** It ran on all 7 packages and built zero models, so its
  empty verdicts there say nothing about correctness.
- On small skeletons I extracted by hand, Gomela confirmed 4 defects that I had already found by reading (T1-T4).
- 21 more findings (R1-R21) come from reading only. They follow from the code but were not executed.
- 5 items are hypotheses (H1-H5).
- Count by label: "found by tool" 0; "found by reading, confirmed by tool" 4; "reading only" 21, plus the hypotheses.

"Confirmed by tool" has a limit: the skeleton is my reading of the code. Gomela proves that the skeleton blocks, not
that the skeleton matches the code. Each has a control with only the suspect ordering or operation changed; every
control was deadlock-free. No Go test or program was run, as the task requires.

Ran 2026-12-23, 06:55 to about 07:02 UTC, inside the 30-minute box. Gomela is commit f92ad583f with the local patch.

## Found by reading, confirmed by tool

### T1. A failed probe stops a service for good instead of restarting it (high)
- Where: internal/run.go:477-483 (liveness), 490-493 (readiness), 510-518 (`restart`), 554-559 (cancel check).
- Expected: types/task.go:47 says of a task that is not alive "it will be restarted if not". Services default to `Always`.
- Observed: the callback sets "failed" and then calls `cancel()`. `p.Run` returns, line 556 sees `context.Canceled`,
  sets "cancelled" and returns before `restart()`. Nothing else starts the task again.
- Input: a service with `livenessProbe: http://localhost:8080/healthz?failureThreshold=1`; the endpoint starts to return 500.
  The process is killed, the phase stays "cancelled", dependants are blocked, and kit keeps running.
- Second path: the process crashes by itself and `restart()` waits 3 s (513). The probe is still running. If it reaches
  its failure threshold in that time, `cancel()` makes the select take `ctx.Done()`, and the restart is lost.
- With `restartPolicy: Never`, the main loop sees "failed" and exits, but the phase is then overwritten with "cancelled".
  `failures` (264) is empty, so `RunSubgraph` returns nil and the graph `onFailure` hook does not run.
- Evidence: skel/probe_bad models the second path: deadlock true, blocked receive of the restart event (m.go:23).
  skel/probe_ok (restart also sent after a cancel): deadlock false. The first path and the `Never` case are by reading.

### T2. `/events` hangs for ever with more than 100 tasks (medium)
- Where: internal/server.go:78-88.
- Expected: the client gets the state of all tasks. Observed: the handler fills a 100-slot channel before anything reads
  it, so send 101 blocks. The send ignores the request context, so the goroutine never ends.
- Input: a workflow with 101 tasks in the subgraph, UI on, one browser opens `/events`.
- Evidence: skel/events_bad (scaled to capacity 2, 3 nodes): deadlock true, blocked send m.go:8.
  skel/events_ok (capacity 3): deadlock false.

### T3. One fsnotify error stops file watching for good (medium)
- Where: internal/run.go:155-187. The loop reads `watcher.Events` but never `watcher.Errors`.
- Library fact: `Errors` is unbuffered, and the one reader goroutine blocks in `sendError` until it is read or the
  watcher is closed (fsnotify backend_inotify.go:157, 177-184, 434-437 in the module cache).
- Input: a watched directory gets more changes than the inotify queue holds (a large checkout), giving
  `ErrEventOverflow`. After that no change re-runs the task, and nothing is logged.
- Evidence: skel/watch_bad: deadlock true, blocked send m.go:9 and blocked receive m.go:12. skel/watch_ok: deadlock false.

### T4. Task goroutines can leak at shutdown (low)
- Where: internal/run.go:402-407 and 236-250. Defers run last-in first-out, so `wg.Done()` runs before
  `events <- poisonPill`. After `wg.Wait()` the drainer is stopped, so the last send may have no reader.
- Schedule: `ctx` is cancelled; the last task calls `wg.Done()`; main closes `drained`; the drainer returns; `events` is
  full; the send blocks for ever. Its deferred `cancel()` then never runs.
- Impact: small, because the process normally exits next. It matters if `RunSubgraph` is called more than once.
- Evidence: skel/drain_bad (unbuffered): deadlock true, blocked send m.go:13. skel/shutdown_bad (two tasks, buffer of 1,
  UI channel): deadlock true, though Gomela lists no blocked operation for it. Both controls (drain_ok, shutdown_ok,
  with `Done` after the send): deadlock false. The real buffer is 2 x tasks, so the real schedule needs a full buffer.

## Reading only: follows from the code, not executed

### Scheduling and lifecycle
**R1. A task with two parents can still run twice (high).** run.go:564-580, 435-444; dispatch.go:16.
The phase becomes "succeeded" (564) before `nextGen()` (436), and the task's hook (568) runs between them.
Schedule: C depends on A and B; A has a slow `onSuccess` hook. A is "succeeded" with gen 0. B finishes and queues C; A does
not block, so C starts with {A:0, B:1}. A's hook ends, gen becomes 1, A queues C, `fresh` is true, and the running C is
cancelled and started again. Expected: C runs once. Without a hook the window is short but exists.

**R2. A readiness probe is ignored when the service has no ports (high).** run.go:498-504.
Only `t.Ports != nil` selects "starting". Input: `readinessProbe: http://localhost:8080/ready` with no `ports`.
Expected: children wait for the probe. Observed: "running / no ports to expose" and children start at once. When the
probe later succeeds, `queueChildren` runs again with a new gen, so the children are cancelled and run a second time.

**R3. A successful `restartPolicy: Always` job queues its children only after the restart (high).** run.go:577-580.
`restart()` waits 3 s and queues the job itself before `queueChildren()`. Expected: children start on success.
Observed: a delay of at least 3 s, and then the job's own restart event is ahead of the child event. If the new run sets
"waiting" or "running" first, the child is blocked and its event is dropped (364). This can repeat on every cycle.

**R4. A service that is not ready counts as ready once it is "stalled" (high).** task_node.go:53-63; verified/phase/phase.go:10;
run.go:306-309. `markStalled` changes "starting" to "stalled", and "stalled" services do not block and count as complete.
Input: a service with `ports: 8080` that needs 60 s to listen and prints nothing. After 30 s kit reports "all requested
tasks are running". With `restartPolicy: Never` kit exits with success (320-325). A child queued by another parent starts early.

**R5. A changed target file cancels the re-run for a changed source (high).** run.go:161-171 and 177-184.
The old debounce timer is stopped before the target check, which happens inside the new timer.
Input: watch `.`, target `app`. `main.go` is written, then `app` is written within 100 ms. The timer for `main.go` is stopped,
the one for `app` returns, and the source change is never built. Expected: ignore target events before touching the timer.

**R6. Changes in a watched directory are skipped as up to date (high).** types/task.go:172-202 (`Skip`) and run.go:447.
The watcher walks directories, but `Skip` stats only the directory itself. Editing a file does not change that mtime.
Input: `watch: src`, `targets: bin/app`, edit `src/a.go` in place. The watcher reports a change, then the task is "skipped".

**R7. A change during "starting" is lost (medium).** run.go:376-383.
Events are dropped while the phase is "starting", but by then the process may already run with the old files. The parent
gens are recorded (376) before the drop, so a parent re-run is lost too. Input: edit a watched file after a service
with ports starts and before its probe succeeds (the first probe is after 5 s by default).

**R8. Interrupting a task that waits for a semaphore reports a failure (medium).** run.go:466-469.
`Acquire` returns the context error and the phase becomes "failed". Input: two jobs share a 1-seat semaphore; press Ctrl-C.
The waiting job is listed under "failed tasks", kit returns an error, and the graph `onFailure` hook runs. Expected: "cancelled".

**R9. The stall timer can expire before the task runs (medium).** run.go:213-222 and 530.
Timers start with the graph, fire once, and are reset only by output. Input: a job that waits 40 s for its parent and then
hangs with no output. At 30 s the phase is "pending", so nothing happens, and the job is never marked stalled.

### Process handling
**R10. The host grace period is not honoured (high).** proc/host.go:35-43 and 57-62.
`exec.CommandContext` sets `Cancel` to `Process.Kill()` (Go 1.27.5 os/exec/exec.go:501), and host.go does not change it.
On cancel the main process gets SIGKILL at once, in a race with the SIGTERM from `stop`. Input: a server with a SIGTERM
handler and `terminationGracePeriodSeconds: 30`. Expected: up to 30 s to clean up. Observed: it is normally killed at once.

**R11. Child processes can survive kit (medium).** proc/host.go:57-63.
`Run` returns after `cmd.Wait()` and does not wait for `stop`. Input: `sh: "(trap '' TERM; exec >/dev/null 2>&1; sleep 1000) & wait"`,
then Ctrl-C. The shell dies, `Run` returns, and kit can exit before `stop` sends the group SIGKILL after the grace period.
On a re-run, the old child can still hold the port when the new run starts.

**R12. HTTP probes have no timeout (high for liveness).** probe.go:30.
`http.Get` uses the default client: no timeout and no context. Input: a server that accepts the connection and never answers.
The probe blocks for ever, so liveness never fails for a hung server.

**R13. TCP probes do not close their connections (medium).** probe.go:27.
The result of `net.Dial` is discarded. The default readiness probe repeats every 5 s, and each success leaves a connection
open until garbage collection closes it. The probed server holds the other end.

**R14. Kubernetes delete wait ignores cancellation (high).** proc/kubernetes.go:242-248.
The loop ends only on NotFound. Input: a changed manifest whose old object has a stuck finalizer, or Ctrl-C during the wait.
After cancel each `Get` returns a context error, so the loop never ends and kit hangs in `wg.Wait()`.

**R15. Containers are reused after workflow-level changes (medium).** proc/container.go:46-47, 65, 78.
The hash covers the task only. Input: change the workflow `env`, an env file's content, a volume's `hostPath`, or a file in
the Dockerfile directory. Observed: the old container is started again with the old settings or image.

**R16. TTY containers lose their output (medium).** proc/container.go:166 and 206.
With `tty: true` Docker sends a raw stream, but `StdCopy` needs multiplex headers and returns "Unrecognized input header".

**R17. A last line with no newline is not shown on the console (low).** log_writer.go:25-32. There is no flush.
Input: `sh: printf hello`. The log file does get the text.

**R18. The UI log view misses output after a re-run (medium).** server.go:125-154 with run.go:520.
`os.Create` truncates the same file, but the reader keeps its old offset. New output is hidden until the file grows past
it. A line longer than 64 KB also ends the stream (`bufio.Scanner` limit).

**R19. A busy UI port crashes kit (medium).** server.go:177-179. `panic` in a goroutine ends the process without stopping tasks
that have already started; host tasks have their own process group. Input: another program uses the UI port.

### Configuration
**R20. `type: service` is treated as a job (medium).** types/task.go:37, 214-219; types/task_type.go; run.go:498.
The comment gives the values as "service" or "job", but the constants are "Service" and "Job", and `Validate` checks neither.
Input: `type: service`. Observed: "job running", default restart policy `Never`, and never complete while it runs.

**R21. Integer ports are truncated, and the printed port can be 0 (medium).** types/ports.go:33; run.go:334.
`uint16(i)` has no range check: `ports: 70000` becomes 4464 with no error (the string form is range-checked). Also
`ports: 8080` leaves `HostPort` at 0 and run.go:334 prints `HostPort`, not `GetHostPort()`: "http://localhost:0".

## Hypotheses (not established)

- **H1.** server.go:80-89: a status change after a node is copied and before `streams.Store` is missed by that client, so the
  UI can show an old phase until the next change.
- **H2.** server.go:166 is called with `go` at run.go:205, so `wg.Add(1)` can race with `wg.Wait()` on a very early shutdown.
  skel/wgadd gave no error, but the model does not check for this misuse, so that is not evidence against it.
- **H3.** proc/kubernetes.go:305-311 and 345-351: `Load` then `Store` is not atomic. Two quick pod updates could start two log
  tails. `LoadOrStore` would prevent it.
- **H4.** Watching a single file: editors that save by rename replace the inode, and the watch may be lost. The fsnotify
  comments advise against watching single files for this reason.
- **H5.** proc/host.go:39: a job that exits 0 but leaves a background child holding stdout may be reported as failed, because
  `cmd.Wait` can return `ErrWaitDelay`. This may be intended.

## What the tool could not handle

| Target | Models | What happened |
|---|---|---|
| internal | 0 | 4 `MODEL ERROR`s: methods of the generic `DAG` (AddNode, AddEdge, findCycle, Subgraph) |
| internal/proc, types, util | 0 | empty CSV files, no error |
| internal/verified/* | 0 | empty CSV files; there is no concurrency to model |

- **`RunSubgraph`, `StartServer` and `probeLoop` were skipped with no line in log.csv.** The README says to read log.csv for
  functions without a model; that is not enough here. I did not fully establish why `RunSubgraph` is skipped. One cause
  that would be sufficient: a reduced copy was rejected with "Channel created in a for loop", as `drained` is (run.go:238).
- Handlers passed to a library call are not modelled: skel/lim_params, shaped like `/events`, gave "Cannot find decl of
  concurrent function" and no model. This is why T2 needed a skeleton.
- Unknown mutexes: warnings at terminal.go:25 and 35, and "Returning a Mutex" at util/key_lock.go:12.
- `for {}` loops are bounded, which gives false deadlocks. skel/copy_run_bad and skel/copy_run_ok, closer copies of the main
  loop, *both* report a deadlock. **I discarded both results.** The same bounding affects skel/lim_nestedgo, whose
  deadlock at n = 0 is not counted either.
- Data is ignored: phases, gens, thresholds, times, files and parsing. R1-R9 depend on phases, gens or timers, and R20-R21 on
  values, so Gomela cannot express them directly. Process signals, HTTP, Docker and Kubernetes are outside its model.
- Livelocks such as R14 are not deadlocks, so it would not report them.

Two skeletons looked for a problem and found none: skel/locks (node lock, task mutex, semaphore, event send) and
skel/status_noui (status and event channels with a UI reader; the name is misleading). Both are deadlock-free for two
tasks or three messages. This covers the skeletons only.

## Files

- skel/: skeletons and limit probes. gomela-out/: Gomela output, including the Promela models.
- run-skel.sh: re-runs everything in skel/. config.yaml: copy of the Gomela bounds file. tmp/: empty.
- No file under internal/ was changed. Two exploratory copies (skel/copy_full, a verbatim copy of internal/*.go, and
  skel/copy_run) and their output were deleted after use; their results are described above.
- The Go tools may have written to the normal Go build cache, which is outside this directory.

## Every command I ran

Long here-documents that only wrote skeleton files are named, not repeated; the files are in skel/ except the two deleted.

    cd /home/user/w-68e7afad; cat TASK.md; ls -laR . | head -80
    date; grep -n -i -A45 gomela /opt/vb3-tools/README.md; ls /opt/vb3-tools
    cat -n on the Go files in internal/, internal/proc, internal/types, internal/util, internal/verified; find verified
    sed -n 45,400p internal/types/task.go
    cat /opt/vb3-tools/bin/gomela /opt/vb3-tools/gomela/config.yaml; ls /opt/vb3-tools/gomela /opt/vb3-tools/smoke/gomela/*
    cat /opt/vb3-tools/smoke/gomela/bad/*.go; head -9 /opt/vb3-tools/README.md
    mkdir -p gomela-out tmp; cp /opt/vb3-tools/gomela/config.yaml .
    export TMPDIR=$PWD/tmp GOPROXY=off PATH=/opt/vb3-tools/bin:$PATH; which go; go version; go list ./...
    timeout 200 gomela $PWD/gomela-out/<pkg with _> ./<pkg>     # internal, internal/proc, internal/util, internal/types,
                                                                # internal/verified/hook, .../phase, .../envvar
    git status --short .; find gomela-out; cut -c1-400 on each gomela-out CSV; ls
    mkdir, cat, sed, python3 to write skel/{events,drain,watch,probe}_{bad,ok}, locks, status_noui, wgadd, and run-skel.sh
    gofmt -l skel; chmod +x run-skel.sh; ./run-skel.sh; ls; find gomela-out/skel_probe_bad
    go list -m -f '{{.Dir}}' github.com/fsnotify/fsnotify; the same for github.com/docker/docker; go env GOROOT
    grep and sed on fsnotify backend_inotify.go and fsnotify.go, docker pkg/stdcopy/stdcopy.go,
        GOROOT os/exec/exec.go, os/exec_unix.go, os/pidfd_linux.go
    gomela $PWD/gomela-out/skel_<n> ./skel/<n>                  # lim_nestedgo, lim_params, lim_ptrwg
    cp internal/*.go internal/index.html skel/copy_full/; gomela on copy_full and copy_run
    GOMELA_FLAGS="-timeout 60" gomela ...                       # copy_run_bad, copy_run_ok
    gomela ...                                                  # shutdown_bad, shutdown_ok
    rm -rf skel/copy_run skel/copy_full gomela-out/skel_copy_run gomela-out/skel_copy_full
    rm -rf tmp/*; find . -newer TASK.md -type f -not -path './skel/*' -not -path './gomela-out/*'
    cat > REPORT.md; date; and a last grep/sed pass to check the cited line numbers
