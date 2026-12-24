# Audit of `internal/` with TLA+ / TLC

## Method and limits

- I read the Go code, wrote 13 small TLA+ modules in `models/`, and checked them with TLC 2.19. No Go code was run.
- "Confirmed" means: TLC gives a counterexample, **and** I matched each step to source lines. It does not mean that the fault was reproduced in the real program.
- Most models have a constant `Fixed`. `Fixed=FALSE` is the code as written; `Fixed=TRUE` is a possible correction, and acts as a control. All 22 controlled checks fail with `FALSE` and pass with `TRUE`. The `Fixed` branches are not reviewed patches.
- The models are small abstractions of one mechanism each, not of the whole engine. Interleavings are found without regard to how probable they are; where the window is narrow I say so.
- `Config.tla` and `Blocking.tla` are direct transcriptions of short functions. There TLC only enumerates inputs, so the evidence is mainly the code reading. They have no stronger standing than that.
- Results: `models/results.txt` (58 checks: 35 violations, 23 passes). Full traces: `models/<check>.out`.

## Summary

| # | Severity | Location | Defect |
|---|---|---|---|
| 1 | High | task_node.go:47, dispatch.go:16 | Service restart does not count as a new parent run: dependents stay dead or stale |
| 2 | High | run.go:474-490, 553-556 | Probe failure becomes "cancelled": no restart, no hook, exit code 0 or idle |
| 3 | High | run.go:507-515, 480, 492 | Probe of a finished run cancels the pending restart |
| 4 | High | run.go:463-466 | Cancel during semaphore wait is recorded as "failed": stops the workflow |
| 5 | High | run.go:114-123 | Debounce timer shared between tasks: only one task re-runs |
| 6 | High | proc/host.go:35 | Process gets SIGKILL at once; no grace period |
| 7 | High | proc/kubernetes.go:242-248 | Delete-wait loop ignores cancellation: shutdown hangs |
| 8 | Medium | task_node.go:59, phase.go:10, run.go:307 | A service that stalls while starting counts as ready |
| 9 | Medium | run.go:495-501 | Readiness probe ignored for a service without ports |
| 10 | Medium | run.go:574-577 | Dependents of an `Always` job are queued after its restart |
| 11 | Medium | proc/host.go:56-62 | Kit exits before the group SIGKILL: orphan processes |
| 12 | Medium | probe.go:22-60 | Callback of an old run changes the state of the new run |
| 13 | Medium | run.go:315 | Skipped service never completes: kit does not exit |
| 14 | Medium | types/task.go:178-201 | Skip check misses edits inside a watched directory |
| 15 | Medium | proc/container.go:46-79 | Container reused after env, volume or image source changes |
| 16 | Medium | run.go:539 | `log: /dev/null` makes a task fail |
| 17 | Medium | probe.go:31 | HTTP probe has no timeout: a hung server is never detected |
| 18 | Medium | types/task_type.go:6 | `type: service` (the documented spelling) is treated as a job |
| 19 | Medium | types/task.go:17, probe.go:43 | Probe without an action passes validation, then panics |
| 20 | Medium | run.go:164-189 | `watcher.Errors` never read: file watching stops after one error |
| 21 | Low | proc/kubernetes.go:306-310, 346-350 | Check-then-store race: duplicate log tails and port-forwards |
| 22 | Low | proc/container.go:190-195 | Old run's stop acts by name and can stop the new run |
| 23 | Low | server.go:72-77 | `/events` blocks for ever with more than 100 tasks |
| 24 | Low | types/ports.go:31-35 | Integer port wraps; null adds port 0 |
| 25 | Low | types/probe.go:84-87 | Probe durations below 1 s become the default; fractions and errors dropped |
| 26 | Low | types/strings.go:28-36 | Double space gives empty argument; later lines dropped |
| 27 | Low | run.go:335 | Prints `http://localhost:0` |

## Confirmed findings

### 1. A service restart is not a new parent run
- **Where:** `task_node.go:47` increments `gen` only for `succeeded`/`skipped`; `dispatch.go:16-27` drops a child event if no parent `gen` increased (used at `run.go:373`).
- **Expected:** `dispatch.go:3-4` says that the child event is sent when a parent "succeeds or becomes ready". A child should run again, or at least recover, when its service parent is ready again.
- **Observed:** a ready service keeps `gen=0`, so every child event after the first is dropped.
- **Schedule A (child stays dead):** services S and C, C depends on S. Both crash. C's restart event arrives while S is not up, so it is dropped as blocked (`run.go:365`). S becomes ready and queues C; the event is dropped as not fresh. S runs and C stays `failed`, with nothing pending.
- **Schedule B (child stale):** S restarts (crash or file change) and becomes ready; C is not re-run. A *job* parent does cause the re-run.
- **Related effect from the same line:** when a service exits 0, it is `succeeded`, `gen` increases, and its children are queued at service *exit*.
- **Evidence:** `ServiceGen.tla`; `gen_alive_FALSE` (13-state trace), `gen_rerun_FALSE`. Both pass if ready increments `gen`.

### 2. A probe failure is overwritten by "cancelled"
- **Where:** `run.go:474-478` and `487-490` set `failed` and call `cancel()`; `run.go:553-556` then sees the cancelled context, sets `cancelled` and returns before the hook and restart code.
- **Expected:** `types/task.go:47`: "it will be restarted if not [alive]". With `restartPolicy: Never`, kit should report the failure.
- **Observed, policy Always (the service default):** the process is stopped and never restarted; `onFailure` does not run.
- **Observed, policy Never:** two outcomes, by timing. (a) The main loop sees `failed`, shuts down, but the final phase is `cancelled`; `failures` is empty and `RunSubgraph` returns nil. (b) The main loop reads the poison pill after the overwrite and kit idles.
- **Input:** service with `livenessProbe: http://localhost:8080/?period=1s&failureThreshold=1`; it answers once, then returns 500.
- **Evidence:** `ProbeRun.tla`; `probe_restart_FALSE`, `probe_report_FALSE`, `probe_idle_FALSE`.

### 3. The probe of a finished run cancels the restart
- **Where:** `restart` waits 3 s on the run context (`run.go:507-515`). The probe goroutines use the same context, which is still live after `p.Run` returns.
- **Expected:** a service that crashes is restarted after 3 s.
- **Observed:** the process is gone, so the probe fails. If it reaches its threshold in that time it calls `cancel()`, `restart` takes `<-ctx.Done()`, and no restart event is sent. The `onFailure` hook runs before the wait, so a slow hook makes the window longer.
- **Input:** service with `ports: [8080]`, `readinessProbe: tcp://localhost:8080?period=1s&failureThreshold=1`; it becomes ready, then exits 1. The default (20 failures, 5 s apart) does not trigger this without a long hook.
- **Evidence:** `probe_wait_FALSE` (6 states: ready, crash, run returns, probe fails while in `restart`); also `probe_window_FALSE`, where the probe wins before the run returns.

### 4. Cancel during a semaphore wait is recorded as a failure
- **Where:** `run.go:463-466` sets `failed` for every `Acquire` error, including `context.Canceled`.
- **Expected:** a re-run replaces the waiting run; an interrupt gives `cancelled`, as at line 553.
- **Observed A:** job J (policy Never) waits for the semaphore. A watched file changes and `doCancel` cancels the wait. J is `failed`; if the main loop handles the poison pill before the new run sets `waiting`, line 296 stops the whole workflow.
- **Observed B:** Ctrl-C while a task waits returns `failed tasks: [...]` and runs the graph `onFailure` hook. No timing is needed.
- **Evidence:** `Sema.tla`; `sema_kill_FALSE` (4 states), `sema_int_FALSE`. `semaphore.go` returns `ctx.Err()` on cancel.

### 5. Debounce is keyed by path only
- **Where:** `run.go:114-123`; callers at 172 and 182 pass `event.Name`.
- **Expected:** each task that watches a file re-runs when it changes.
- **Observed:** each task has its own watcher, but the timer map is shared. The second notification stops the first task's timer.
- **Input:** tasks A and B, both with `watch: [go.mod]` and the same `workingDir`. Write `go.mod` once: only the task notified last runs.
- **Evidence:** `Debounce.tla`, `debounce_FALSE`; passes with a key per task.

### 6. The process is killed without a grace period
- **Where:** `proc/host.go:35` uses `exec.CommandContext(ctx, ...)` and does not set `cmd.Cancel`. The default is `cmd.Process.Kill()` (`os/exec/exec.go:501-502`).
- **Expected:** SIGTERM, then `terminationGracePeriodSeconds` (default 3 s), then SIGKILL, as in `stop` (lines 65-81).
- **Observed:** on cancel, os/exec sends SIGKILL to the leader at the same time as `stop` sends SIGTERM. A database or server cannot shut down cleanly.
- **Input:** `command: [postgres, ...]`, `terminationGracePeriodSeconds: 30`, then Ctrl-C.
- **Evidence:** `HostStop.tla`, `host_grace_FALSE` (3 states).

### 7. Kubernetes delete-wait loop never ends after cancel
- **Where:** `proc/kubernetes.go:242-248`. The loop leaves only on `IsNotFound(err)`.
- **Expected:** cancel ends the run.
- **Observed:** after cancel, `Get(ctx, ...)` returns a context error for ever. `Run` does not return, `wg.Wait()` (`run.go:250`) blocks and kit hangs on Ctrl-C. A lasting API error (for example, forbidden) has the same effect.
- **Input:** change a manifest of a resource with a slow finalizer; press Ctrl-C during deletion.
- **Evidence:** `K8sDelete.tla`, liveness property `Stops` fails in `k8sdel_FALSE`.

### 8. "Stalled while starting" is treated as ready
- **Where:** `markStalled` accepts `starting` (`task_node.go:59`); `phase.Blocked` (`phase.go:10`) and the completion check (`run.go:307-310`) treat `stalled` as running for a service.
- **Expected:** dependents wait for the readiness probe.
- **Observed:** after 30 s without output, an unready service unblocks dependents, and is counted in "all requested tasks are running". With `restartPolicy: Never` kit exits with success.
- **Schedule:** C depends on service P and job J. P is slow and silent. P becomes `stalled` from `starting`; J succeeds and queues C; C starts although P was never ready.
- **Evidence:** `Gate.tla`; `gate_stall_FALSE`, `gate_done_FALSE`.

### 9. Readiness probe ignored when a service has no ports
- **Where:** `run.go:495-501` tests only `t.Ports != nil`.
- **Expected:** phase `starting` until the probe succeeds.
- **Observed:** phase `running` ("no ports to expose") and children queued immediately.
- **Input:** `sh: ./server`, `readinessProbe: http://localhost:8080/ready`, no `ports`, and a dependent task.
- **Evidence:** `gate_noports_FALSE`.

### 10. Dependents of an `Always` job are queued after the restart
- **Where:** `run.go:574-577`: `restart()` and then `queueChildren()`.
- **Expected:** the child runs when the job succeeds.
- **Observed:** the child event is at least 3 s late and comes after the parent's own restart event. If the new run sets `waiting` before the main loop reads the child event, the child is blocked. The race repeats each cycle, so the child may be delayed many times.
- **Input:** job P with `restartPolicy: Always`, child C.
- **Evidence:** `AlwaysJob.tla`, `always_FALSE`; passes if the order is reversed.

### 11. Kit exits before it kills the rest of the process group
- **Where:** `proc/host.go:56-62`: the goroutine that sleeps and then sends SIGKILL is not joined.
- **Expected:** no process of the group is alive after exit.
- **Observed:** `cmd.Wait` returns when the leader is dead and its pipes are closed. Kit can exit during the 3 s sleep, and the SIGKILL is never sent.
- **Input:** `sh: "(trap '' TERM; exec sleep 1000) >/dev/null 2>&1 & wait"`, then Ctrl-C. A child that still holds stdout delays `Wait` and hides the defect.
- **Evidence:** `host_orphan_FALSE`.

### 12. A probe callback of an old run changes the new run
- **Where:** `probe.go:22` checks the context, then dials (26-44) and calls back (57, 60) without a second check. The callback writes to the shared `TaskNode`.
- **Expected:** only the current run changes the phase.
- **Observed:** run 1's probe is in flight when a re-run starts. Its late success sets run 2 to `running` and queues children before run 2 is ready. A late failure sets `failed`.
- **Note:** narrow for TCP on localhost; wide for a slow HTTP endpoint (no timeout, see 17).
- **Evidence:** `StaleProbe.tla`, `stale_FALSE` (5 states).

### 13. A skipped `Always` task never completes
- **Where:** `run.go:315` keeps every `Always` task in `pendingTasks`, also when it is `skipped`.
- **Expected:** a skipped task will not restart, so it is complete.
- **Observed:** `pendingTasks` never becomes empty. Kit reports "all requested tasks are running" and idles.
- **Input:** `taskNames=[svc, test]`, `tasksToSkip=[svc]`, `svc` a service.
- **Evidence:** `cfg_SkippedIsDone`.

### 14. Skip check does not see edits in a watched directory
- **Where:** `types/task.go:179-187` stats only the path itself.
- **Expected:** `types/task.go:83`: skip only if the targets are newer than the watched files.
- **Observed:** an in-place edit of a file does not change the mtime of its directory. The watcher (which does walk directories) triggers a re-run, and the task is then `skipped` with a stale target.
- **Input:** `watch: [src]`, `targets: [bin/app]`; build, then edit `src/main.go` in place.
- **Evidence:** `cfg_SkipSound`: directory time 0, file time 1, target time 1.

### 15. Containers are reused when their inputs changed
- **Where:** `proc/container.go:46-47` hashes only the `Task`; line 78 skips build and pull if the hash matches, and the create conflict is ignored (178).
- **Expected:** new environment, volume paths or image source give a new container.
- **Observed:** the old container starts again. Not in the hash: workflow-level `env` and `envfile`, *content* of a task `envfile`, `volumes`, and the build directory of an image with a Dockerfile.
- **Input:** task with `image: ./app` and `watch: ./app`; run once, edit `app/Dockerfile`: the log says "container already exists, skipping build/pull".
- **Evidence:** `cfg_ReuseSound`.

### 16. `log: /dev/null` makes tasks fail
- **Where:** `run.go:539-541` returns the error of `file.Sync()` from the writer.
- **Expected:** `types/task.go:41` documents `/dev/null` as a valid value.
- **Observed:** `fsync` on a device without sync support returns EINVAL, so the first write fails, os/exec stops the copy, and `cmd.Wait` returns that error (or the process gets SIGPIPE).
- **Input:** `log: /dev/null`, `command: echo hi`.
- **Evidence:** `cfg_LogWritable`. This relies on the documented `fsync(2)` EINVAL behaviour, which I did not run.

### 17. HTTP probe has no timeout
- **Where:** `probe.go:31`, `http.Get` with the default client; the request also ignores `ctx`.
- **Expected:** a deadlocked server fails its liveness probe.
- **Observed:** a server that accepts but does not answer blocks the probe loop. `failures` never increases, and the goroutine outlives the run.
- **Evidence:** `http_FALSE`.

### 18. `type: service` is treated as a job
- **Where:** constants `Job`/`Service` (`types/task_type.go:6-7`), no normalisation or validation (`types/task.go:204-207`), but the field doc at `types/task.go:37` says `"service" or "job"`.
- **Observed:** the task takes the job branch: default policy `Never`, and dependents stay blocked while it runs.
- **Input:** `type: service`, `command: ./worker`, with a dependent.
- **Evidence:** `cfg_TypeCase`.

### 19. A probe with no action panics
- **Where:** `Validate` (`types/task.go:17-33`) does not check probes; `probe.go:43` panics in a goroutine.
- **Input:** `livenessProbe: {periodSeconds: 5}`. After 5 s the whole kit process crashes; host processes, which are in their own groups, are left behind.
- **Expected:** a validation error at start.
- **Evidence:** `cfg_ProbeUsable`.

### 20. `watcher.Errors` is never received
- **Where:** `run.go:164-189` selects only `ctx.Done()` and `watcher.Events`.
- **Observed:** in the pinned fsnotify, `Errors` is unbuffered (`backend_inotify.go:157`) and `sendError` (177-184) blocks the only reader goroutine. After one error, for example a queue overflow (434-435), that task gets no more file events.
- **Input:** a large `git checkout` in a watched tree that overflows the inotify queue.
- **Evidence:** `watcherr_FALSE`.

### 21. Duplicate pod log tails and port-forwards
- **Where:** `proc/kubernetes.go:306-310` and `346-350`: `Load` then `Store`, in one goroutine per informer event; `LoadOrStore` is needed.
- **Schedule:** two quick updates for a pod; both goroutines `Load` "absent", then both `Store`. Each log line appears twice. For ports, the second bind fails and its deferred `Delete` clears the flag of the first.
- **Evidence:** `PodOnce.tla`, `podonce_FALSE`.

### 22. The stop of an old container run can stop the new one
- **Where:** `proc/container.go:190-195`, `256-283`: the goroutine looks up the container by *name* after its context ends and is not joined.
- **Schedule:** a container exits by itself; after 3 s `restart` calls `cancel()` and queues the task (`run.go:512-513`). If the new run starts the container before the old goroutine lists it, `ContainerStop` stops the new run.
- **Note:** narrow. Both sides make several Docker calls and the old one normally wins.
- **Evidence:** `ContStop.tla`, `contstop_FALSE`.

### 23. `/events` blocks with more than 100 tasks
- **Where:** `server.go:72-77`: one node per task goes to a channel of 100 before the loop that reads it starts.
- **Observed:** with 101 nodes the handler blocks for ever, sends nothing, and leaks on disconnect.
- **Evidence:** `sse101_FALSE` fails; `sse100` passes.

### 24. Integer and null ports
- **Where:** `types/ports.go:31-35`.
- **Observed:** `ports: 70000` becomes 4464 and `ports: -1` becomes 65535, without an error; the string form rejects both. JSON null (a blank `ports:`) decodes into the integer as 0 without an error and appends `Port{0}`. The task then becomes a service that probes port 0 and is never ready. `encoding/json` does call `UnmarshalJSON` for null on a non-pointer field.
- **Evidence:** `cfg_PortRange`, `cfg_NullNoop`.

### 25. Probe durations are truncated
- **Where:** `types/probe.go:84-87`.
- **Observed:** `period=500ms` becomes 0, which means the 5 s default; `period=1500ms` becomes 1 s. Parse errors are discarded, so `period=2` (no unit) and `failureThreshold=x` also give the defaults.
- **Evidence:** `cfg_PeriodKept`.

### 26. String lists lose or add items
- **Where:** `types/strings.go:28-36`: a CSV reader with a space as separator and one `Read()`.
- **Observed:** `command: "a  b"` gives `["a","","b"]`. A multi-line value keeps only its first record, so `dependencies: |` with `a` and `b` on two lines drops `b` silently.
- **Evidence:** `cfg_WordsNoEmpty`, `cfg_WordsAll`.

### 27. Wrong port in the "running" message
- **Where:** `run.go:335` uses `port.HostPort`, not `GetHostPort()`.
- **Input:** `ports: 8080` as an integer, or `{containerPort: 8080}`: prints `http://localhost:0`.
- **Evidence:** `cfg_PrintedPort`.

## Hypotheses (code reading only, not modelled)

- `types/envfile.go:10`: `type Envfile Strings` does not inherit `Strings.UnmarshalJSON`, so `envfile: .env` (a plain string, as the field doc suggests) should fail to decode. High confidence.
- `proc/container.go:206`: with `tty: true` Docker sends a raw stream, but `StdCopy` expects framed data. Output would be lost. High confidence.
- `proc/container.go:94, 141`: build and pull errors come inside the JSON stream; the code only copies it. A failed build could continue with an old image.
- `proc/container.go:97`: `imagePullPolicy: IfNotPresent` pulls in the same way as `Always`.
- `proc/kubernetes.go:188-203`: `NestedMap` returns a nil map when labels are absent; the write to it would panic.
- `proc/kubernetes.go:139`: a trailing `---` gives an empty document, and the discovery client rejects an empty group version.
- `proc/kubernetes.go:148`: objects are sorted per file, so a namespace in a later file is applied too late.
- `probe.go:28`: the TCP connection is never closed; it stays open until garbage collection.
- `log_writer.go:25-32`: a last line without a newline never reaches the console.
- `run.go:315`: a requested service with policy `Never` counts as complete when it is running, so kit would stop it at once. This may be intended.
- `run.go:519`: if the log file cannot be created, the restart policy and the hook are not applied.
- `run.go:171-186`: rename and remove events are ignored, and a watch on a single file is probably lost when an editor replaces the file.
- `run.go:206` with `server.go:160`: `wg.Add` runs in a goroutine and can race with `wg.Wait`.
- `util/key_sema.go:22-27`, used at `run.go:461`: a semaphore configured with 0 seats blocks its tasks for ever, with no validation error.
- Lifecycle hook names are not validated at start; an unknown name is only logged when the hook should run.

## Looked at, no defect found (by reading)

Cycle detection and `Subgraph` (`dag.go`), hook choice (`verified/hook`), `IndexEq`, drain of `events` during shutdown, storing `cancel` before the goroutine starts, and the mutex-then-semaphore lock order.

## Notes on the constraints

- No production file was changed. All created files are `REPORT.md` and `models/`.
- Outside this directory I read only the Go standard library source, the module cache, and the directory listing of `/opt/vb2-tools`.
- One exception to "keep every file inside": the output of one `cat` command was long, and the agent tool itself saved a copy under `/root/.claude/projects/.../tool-results/`. I did not open or remove it; I read the files again in smaller parts.
- The one `java -version` call did not disable JVM perf data, so the JVM may have made a short-lived file in the system temporary directory. All TLC runs used `-XX:-UsePerfData` and a temporary directory in `models/tmp`.

## Commands run

All from this directory or its subdirectories. `$M` = `/root/go/pkg/mod`, `$G` = `/usr/local/go/src`.

```
cat TASK.md; ls -laR . | head -100
cat -n run.go dispatch.go | cut -c1-220
for f in dag.go task_node.go probe.go log_writer.go func_writer.go color.go terminal.go server.go util/*.go verified/*/*.go proc/host.go proc/noop.go proc/proc.go; do cat -n $f; done
for f in types/*.go; do cat -n $f; done            # then again in two parts
cat -n proc/container.go proc/kubernetes.go
ls /opt/vb2-tools; java -version; head -12 go.mod
ls -d $M/github.com/fsnotify/* $M/k8s.io/* $M/github.com/docker/* $M/golang.org/x/sync* $G/os/exec
grep -n "Errors\b\|sendError\|Q_OVERFLOW" $M/github.com/fsnotify/fsnotify@v1.6.1*/backend_inotify.go
grep -n "should not be empty\|shouldn't be empty\|len(groupVersion) == 0" -r $M/k8s.io/client-go*/discovery/discovery_client.go
grep -n "cmd.Cancel = \|Process.Kill()" $G/os/exec/exec.go
grep -n -A12 "^func NestedMap(\|^func nestedMapNoCopy" $M/k8s.io/apimachinery*/pkg/apis/meta/v1/unstructured/helpers.go
grep -n -A45 ") Acquire(" $M/golang.org/x/sync*/semaphore/semaphore.go
mkdir -p models/tmp; cat > models/*.tla, run.sh, all.sh  (heredocs); chmod +x *.sh
grep in $G/encoding/json/*.go, $G/encoding/csv/reader.go, $G/net/fd_*.go, $M/github.com/docker/docker@v27.5.1+incompatible/{client/container_logs.go,pkg/jsonmessage/jsonmessage.go}
sed -n 85,135p .../pkg/stdcopy/stdcopy.go; sed -n 10,40p .../client/container_logs.go
sed -n 425,500p $G/encoding/json/decode.go; sed -n 165,200p .../fsnotify@v1.6.1*/backend_inotify.go; grep -n "envfile\|EINVAL" -i $G/os/file_posix.go
./all.sh | tee results.txt      # run 1: every check stopped on an option that this TLC does not have
sed -i 's/ -noGenerateSpecTE//' run.sh; ./all.sh | tee results.txt; ls     # run 2: PodOnce.tla did not parse
grep / sed / awk on models/*.out to print the traces
sed -i ... PodOnce.tla ProbeRun.tla all.sh      # add EXTENDS Naturals; add WindowSafe check
./all.sh > results.txt          # run 3: final, 58 checks
grep / sed on results.txt and probe_wait_FALSE.out; find models/tmp -type f | wc -l; rm -rf models/tmp/*
find . -newer TASK.md -type f -not -path './models/*'; find internal -newermt '2026-12-23 01:30' -type f
sed -i 's/dispatch.go:24-35/dispatch.go:16-27/' models/ServiceGen.tla     # comment only
cat > REPORT.md  (heredoc)
sed / grep / ls to check line numbers and that the report was saved
```

Each check runs this command (from `models/run.sh`):

```
java -XX:-UsePerfData -Djava.io.tmpdir=$PWD/tmp -XX:+UseParallelGC -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 2 -metadir tmp/<check> -config <check>.cfg <module>.tla
```
