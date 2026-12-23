# Audit of the workflow engine under `internal/`

Method: read all Go code under `internal/`, model the suspect paths in TLA+, check with TLC. No Go was run.

**What "confirmed" means here.** The code path is read directly from the source, and either TLC gives a
counterexample on a model transcribed from it, or (marked *code-read*) the source or the pinned library source
is decisive alone. None of it was reproduced against the running program. The models are small hand
transcriptions, one mechanism each. They show that a schedule is possible, not how likely it is.
Most models have a `Fix` constant: `FALSE` is the code, `TRUE` is the same model with only the suspected
cause changed. In all 21 such pairs, `FALSE` is violated and `TRUE` passes, which ties the violation to the cause.
The fix variants are diagnostic, not proposed patches.

Evidence: `models/*.tla`, `models/cfg/`, traces in `models/out/<name>.txt`, results in `models/summary.txt`.
Re-run with `models/run.sh`.

## Confirmed: high impact

### 1. A failed probe never restarts the task, and its failure is lost
- **Where:** `run.go:477-482`, `490-493`, `555-559`
- **Expected:** the task is restarted (`types/task.go:47`: "it will be restarted if not"); with policy `Never`, kit exits with an error.
- **Observed:** the callback sets `failed` and cancels the run. `p.Run` returns, `ctx.Err()` is `Canceled`, the phase
  becomes `cancelled`, and the function returns before the hook and the restart.
- **Schedule:** (a) A default-policy service whose liveness or readiness probe reaches `failureThreshold` stays down for ever, and kit
  keeps waiting. (b) Policy `Never`: failed -> main loop cancels the graph -> phase overwritten with `cancelled` -> no failures
  found -> `RunSubgraph` returns nil. `onFailure` does not run in either case.
- **Evidence:** `ProbeFail-AlwaysRestarts-code`, `ProbeFail-NeverReportsFailure-code`.

### 2. Legacy array-form tasks lose their names
- **Where:** `types/task_type.go:16` with `types/named_task.go:4-8`, `types/tasks.go:10-17`
- **Expected:** `[{"name":"a",...},{"name":"b",...}]` gives tasks `a` and `b`.
- **Observed:** `NamedTask` embeds `Task`, so `(*Task).UnmarshalJSON` is promoted and decodes the whole object.
  `Name` is never set, so every entry is stored under `""` and only the last one survives.
- **Input:** `{"tasks":[{"name":"a","sh":"true"},{"name":"b","sh":"true"}]}`, then run `a`: `task "a" not found in workflow`.
- **Evidence:** `Config-Legacy` (the model encodes Go's method promotion rule; it does not derive it).

### 3. Cancelling a run that waits for a semaphore counts as a task failure
- **Where:** `run.go:466-469`
- **Expected:** `cancelled`, as for a run cancelled at line 556.
- **Observed:** `Acquire` returns the context error and the phase becomes `failed`.
- **Schedule:** (a) Job `b` (default policy `Never`) waits for a semaphore; edit a file it watches; the old run sets
  `failed`; if the main loop handles that pill before the new run sets `waiting`, it stops the whole workflow. (b) Ctrl-C while `b`
  waits: kit returns `failed tasks: [b]` and runs the graph `onFailure` hook.
- **Evidence:** `SemaWait-EditDoesNotKillGraph-code`, `SemaWait-InterruptIsNotFailure-code`.

### 4. An edit while a dependency is unfinished disables file watching for that task
- **Where:** `run.go:361-363` (early `continue`), `376` (only reset), `165`/`178` (compare-and-swap)
- **Expected:** later edits re-run the task.
- **Observed:** the blocked event is dropped without clearing `changed`. The later `childEvent` does not clear it either,
  so each later compare-and-swap fails and no event is sent.
- **Schedule:** `test` depends on `build`. Edit a file watched by `test` while `build` runs. `build` ends and `test` runs. All later
  edits are ignored, until some other plain event (a restart) starts `test`.
- **Evidence:** `Watch-EditsArePickedUp-code`.

### 5. A slow, silent service is treated as ready once it is "stalled"
- **Where:** `task_node.go:57-67`, `verified/phase/phase.go:10-11`, `run.go:303-306`
- **Expected:** a service that is still `starting` blocks its children and is not complete.
- **Observed:** after 30 s without output, `starting` becomes `stalled`, which does not block for services and counts as complete.
- **Schedule:** a database needs 40 s to open its port and prints nothing. At 30 s it is `stalled`. A file edit on a child, or
  another parent finishing, starts the child before the port is open. With `restartPolicy: Never` or `OnFailure`, the next pill
  makes kit exit with success although the service was never ready.
- **Evidence:** `Stalled-ChildNeedsReady-code`, `Stalled-ExitNeedsReady-code`.

### 6. One missed readiness probe restarts all dependants
- **Where:** `probe.go:45-57`, `run.go:487-489`
- **Expected:** below `failureThreshold` the service is still ready, so nothing happens.
- **Observed:** one failure resets `successes` to 0; the next success equals `successThreshold` again, so the ready callback
  runs again. `queueChildren` increases `gen`, the child event is "fresh", and the running child is cancelled and re-run.
- **Input:** default thresholds (1 and 20), probe results `ok, fail, ok`.
- **Evidence:** `Readiness-BlipDoesNotRestartChildren-code`.

### 7. The readiness probe is ignored for a service without `ports`
- **Where:** `run.go:498-504`
- **Expected:** children wait for the explicit `readinessProbe`.
- **Observed:** the `Ports == nil` branch sets `running` and queues the children at once, before the process has even started.
  When the probe succeeds, the children are queued again and restarted.
- **Input:** `{"type":"Service","sh":"...","readinessProbe":"tcp://localhost:8080"}` with one dependant.
- **Evidence:** `Readiness-ChildNeedsReady-code`.

### 8. Host processes get SIGKILL at once; the grace period is not honoured
- **Where:** `proc/host.go:35`, `56-61`, `65-81`
- **Expected:** SIGTERM, then `terminationGracePeriodSeconds`, then SIGKILL.
- **Observed:** `exec.CommandContext` with no `cmd.Cancel` override kills the direct child as soon as the context ends
  (Go `os/exec/exec.go:501-502`), concurrently with the SIGTERM to the group.
- **Input:** `command: ["./server"]` with a SIGTERM handler that flushes data, then Ctrl-C or an edit. The handler is cut off.
- **Evidence:** `HostStop-GraceHonoured-code`.

### 9. Child processes can overlap the next run or outlive kit
- **Where:** `proc/host.go:56-62`
- **Expected:** a run ends only when its process group is gone (`task_node.go:38`: "two instances of a task don't run at once").
- **Observed:** `Run` returns when the direct child is dead and the output pipes are closed. Nothing waits for `stop()`.
- **Schedule:** `sh: "./server >/tmp/x 2>&1 & wait"`, where `server` is slow to stop or ignores SIGTERM. (a) Edit: the new run starts
  while the old server holds the port. (b) Ctrl-C: kit exits before the SIGKILL step and the server stays as an orphan.
- **Evidence:** `HostStop-NoOverlap-code`, `HostStop-NoOrphan-code`.

### 10. Up-to-date check ignores files inside watched directories
- **Where:** `types/task.go:178-187`
- **Expected:** the task runs if a watched file is newer than a target (`types/task.go:83`).
- **Observed:** only the directory's own mtime is read, and editing an existing file does not change it. The file watcher does
  walk the tree, so an edit triggers a run that is then `skipped`.
- **Input:** `watch: src`, `targets: bin/app`; build, then edit `src/main.go` in place. The stale binary is kept.
- **Evidence:** `Config-SkipOK` (trace: directory time 0, file time 1, target time 1). TLC stops at that equal-time case; a file
  strictly newer than the target is skipped by the same expression, `target > dir`.

### 11. Containers are reused when their real inputs changed
- **Where:** `proc/container.go:46-47`, `65`, `78-79`
- **Expected:** a rebuild or re-create when the image source, workflow `env`, env files or volumes change.
- **Observed:** the hash covers only the `Task`. With an equal hash, build and pull are skipped and the create conflict is ignored.
- **Input:** `image: ./app`, `watch: ./app`. Edit `app/main.go`: the re-run logs "container already exists, skipping build/pull" and
  runs the old image. A changed workflow-level `env` is also not applied.
- **Evidence:** `Config-HashOK`.

### 12. Shutdown hangs while a Kubernetes resource is being replaced
- **Where:** `proc/kubernetes.go:242-248`
- **Expected:** cancelling the run ends it.
- **Observed:** the loop leaves only on `NotFound`. With a cancelled context `Get` returns a different error, so it loops for ever and
  `wg.Wait()` never returns. Any other permanent `Get` error does the same.
- **Schedule:** a changed manifest whose object has a slow finalizer; press Ctrl-C during the wait.
- **Evidence:** `K8sDelete-ShutdownEnds-code`.

## Confirmed: medium impact

### 13. A stale restart timer re-runs a task that has since succeeded
- **Where:** `run.go:510-518`
- **Expected:** `restartPolicy: OnFailure` does not re-run after success.
- **Observed:** the timer checks only the current phase, not which run it belongs to, and accepts `succeeded`.
- **Schedule:** t=0 run 1 fails; t=1 edit starts run 2; t=2 run 2 succeeds; t=3 the timer starts run 3.
- **Evidence:** `Restart-OnFailureDoesNotRerunSuccess-code`.

### 14. A task with two parents can still run twice
- **Where:** `run.go:564` and `584` (`436`), `dispatch.go:16-27`
- **Expected:** one child run per set of parent runs (stated in `dispatch.go:12-15`).
- **Observed:** a parent is unblocked at `succeeded`, but `gen` increases only after its `onSuccess` hook.
- **Schedule:** `p` succeeds and runs a 10 s hook; `q` succeeds and queues `c`; `c` starts having seen `gen(p)=0`; the hook ends and
  `gen(p)=1`; `c` is cancelled or run again. Without a hook the window is very short.
- **Evidence:** `Diamond-ChildRunsOnce-code`.

### 15. A superseded run still queues the children after its hook
- **Where:** `run.go:571-584`
- **Expected:** only the latest run starts the children.
- **Observed:** after `unlock()` and the hook, the old run does not check whether it was cancelled.
- **Schedule:** run 1 is in a long hook; an edit starts run 2, which succeeds and starts the child; hook 1 ends and the child is
  restarted. For the same reason the old run can also arm a restart timer.
- **Evidence:** `StaleRun-OneStartPerLatestRun-code`.

### 16. Probes continue after the process has ended
- **Where:** `run.go:400`, `483`, `495`, `561-572`; `probe.go:21-57`
- **Expected:** no probe result changes the phase of a run that has ended.
- **Observed:** the context lives until the hook ends, and a dial in progress is not cancelled and is not re-checked before the callback.
- **Schedule:** (a) A `type: Job` task with a `livenessProbe` exits 0 and has a long `onSuccess` hook. The probe reaches its failure
  threshold and `succeeded` becomes `failed`; with policy `Never` the workflow fails. (b) A probe connects just before a service
  crashes; its callback overwrites `failed` with `running`; the restart timer sees `running` and the service is never restarted.
- **Evidence:** `AfterExit-ExitZeroStaysSucceeded-code` (threshold 2 in the model), `AfterExit-CrashRestarts-code`.

### 17. The stop of an old container run can kill the new run
- **Where:** `proc/container.go:190-195`, `256-278`
- **Expected:** a run stops only its own container start.
- **Observed:** `stop` runs asynchronously and finds the container by name; both runs use the same container.
- **Schedule:** run 1's container has exited and its hook is running; an edit cancels run 1 and starts run 2; `stop` looks up the
  container, run 2 starts it, then `ContainerStop` arrives.
- **Evidence:** `ContainerStop-OldRunDoesNotKillNew-code`.

### 18. A watcher error stops file watching for ever
- **Where:** `run.go:155-183` (never receives from `watcher.Errors`)
- **Expected:** errors are logged and watching continues.
- **Observed:** in the pinned fsnotify, `Errors` is unbuffered and `sendError` blocks the only reader goroutine
  (`backend_inotify.go:157, 177-184, 434-437`).
- **Input:** an inotify queue overflow, for example a very large `git checkout` in a watched tree.
- **Evidence:** `WatcherErr-EditsSeen-code`.

### 19. Watching a single file stops after an atomic save (*code-read*)
- **Where:** `run.go:143-148`, `159-182`
- **Expected:** saving a watched file always re-runs the task.
- **Observed:** when an editor saves by rename, the watched inode is deleted or moved. fsnotify removes the watch
  (`backend_inotify.go:448-457`), the code handles only `Write` and `Create`, and never adds the watch again.
- **Input:** `watch: main.go`, then `mv main.go.tmp main.go`.

### 20. Docker build and pull errors are not detected (*code-read*)
- **Where:** `proc/container.go:94`, `141`
- **Expected:** a failed build fails the task with the build error.
- **Observed:** the daemon reports errors after the response starts as `errorDetail` messages in the JSON stream (docker `pkg/jsonmessage`).
  The code only copies the stream to the output.
- **Input:** a Dockerfile with `RUN false`. The task goes on to create the container, from an older image with the same tag if there is one.

### 21. Log tails and port forwards can be started twice
- **Where:** `proc/kubernetes.go:306-311`, `346-351`
- **Expected:** one per container or host port.
- **Observed:** `Load` then `Store` is not atomic. Both goroutines can go on; the first to end deletes the key of the other.
- **Schedule:** two pod updates close together: duplicate log lines, or "error while port-forwarding" from the second listener.
- **Evidence:** `K8sOnce-OneActive-code`.

### 22. Output of `tty: true` containers is lost (*code-read*)
- **Where:** `proc/container.go:166`, `206`
- **Expected:** the output is shown.
- **Observed:** a TTY log stream has no multiplexing headers (docker `client/container_logs.go:19-24`), but it is always
  passed to `stdcopy.StdCopy`, which needs them.

### 23. A UI port that is in use crashes kit (*code-read*)
- **Where:** `server.go:171-173`
- **Expected:** an error and an orderly stop.
- **Observed:** `panic` in a goroutine ends the process with no shutdown. Host tasks have their own process groups and keep running.
- **Input:** start two kit instances with the same UI port.

## Confirmed: low impact

| # | Where | Input -> observed (expected) | Evidence |
|---|---|---|---|
| 24 | `types/ports.go:34-36` | `ports: 65616` -> port 80 (a range error) | `Config-PortNum` |
| 25 | `run.go:331` | `ports: 8080` as a number, or `[{containerPort: 8080}]` -> prints `http://localhost:0` (8080); should use `GetHostPort()` | `Config-Banner` |
| 26 | `types/ports.go:55` | `ports: "8080 80"` -> marshalling (container hash, `/dag`) sorts the shared slice, so the default readiness probe moves from 8080 to 80 on the next run; also an unsynchronised write | `Config-ProbePort` |
| 27 | `types/probe.go:84-87` | `?period=500ms` -> 5 s; `1500ms` -> 1 s (as given, or an error) | `Config-Period` |
| 28 | `types/strings.go:28-37` | `"a\nb"` -> only `a`; `"a  b"` -> an extra empty argument | `Config-SplitOK` |
| 29 | `probe.go:27` | a successful TCP probe never closes its connection; one descriptor is held per period until garbage collection | *code-read* |
| 30 | `probe.go:42` | `livenessProbe: {}` -> panic of the whole process (a validation error) | *code-read* |
| 31 | `proc/container.go:97` | `imagePullPolicy: IfNotPresent` -> always pulls when the container does not exist | *code-read* |
| 32 | `proc/kubernetes.go:139-155` | a file that ends with an empty `---` document -> the empty object is sent to API discovery (skip it) | *code-read* |
| 33 | `proc/kubernetes.go:188-203` | a Deployment without `matchLabels` or template labels -> write to a nil map, panic (an error) | *code-read* |
| 34 | `server.go:72-77` | more than 100 tasks -> `/events` blocks before it sends anything | *code-read* |
| 35 | `server.go:119-149`, `run.go:520` | a re-run truncates the log; an open `/logs/{task}` stream stays at its old offset and misses the new output until the file is longer again | *code-read* |
| 36 | `run.go:459`, `471`, `572` | the task mutex and semaphore stay held during the hook, so the next run waits anyway, against the comment at 569-570 | *code-read* |
| 37 | `run.go:520-524` | the log file cannot be created -> `failed` with no restart, even with policy `Always`; children of a service without ports are already queued | *code-read* |

## Hypotheses and design questions (not confirmed defects)

- **H1. A running service with policy `Never` or `OnFailure` makes kit exit** (`run.go:303-313`). The behaviour is certain
  (`Stalled-ExitNeedsProcessEnd-code`): when the only requested task is such a service, kit exits and stops it as soon as it is ready.
  The intent is unclear, but the comment at line 280 says "succeeded or skipped".
- **H2.** `host.stop` sends SIGKILL to the group id one grace period after every normal exit as well (`host.go:26`, `56-60`, `75-76`).
  If the pid was reused as a group id by then, it hits an unrelated group. Very unlikely.
- **H3.** `ContainerStart` cancelled after the daemon accepted it leaves the container running, because `stop` is registered later
  (`container.go:187-195`).
- **H4.** `Since` is taken after the start, with one-second resolution (`container.go:200`), so the first output lines may be lost if
  the second changes in between.
- **H5.** `restartPolicy` and `type` values are not validated. `restartPolicy: never` means "restart on failure", although `type` is case-insensitive.
- **H6.** `ports:` with an empty (null) value probably gives one port 0 and so turns a job into a service (`types/ports.go:34-36`). This depends on
  how the decoder treats null.
- **H7.** Directories created quickly one inside the other (`mkdir -p a/b`) may be only partly watched (`run.go:171-174`).
- **H8.** A semaphore configured with 0 seats blocks its tasks until shutdown, with no error.

## Limits

- Not modelled: Docker and Kubernetes server behaviour, the HTTP server, terminal output, and the main loop as one complete model. Interactions
  between several of the defects above were not explored.
- `index.html` was not audited.
- No defect was found in `findCycle`, `Subgraph`, the hook choice, or `IndexEq`. These were only read, not checked with TLC.
- Two side effects outside this directory: the tool harness saved two long command outputs in its own cache (they were not read from there), and
  the JVM may write its usual `hsperfdata` file in the system temporary directory. No other file was created outside.
- The first TLC batch had syntax errors in some models. They were corrected and the whole batch was run again; only the second batch is reported.

## Commands run

All from `/home/user/w-2b972d0c` or below. The exact TLC command for each model is in `models/run.sh`.

1. `cat TASK.md && ls -laR . | head -100`
2. `cat -n` on every `.go` file under `internal/` (several calls; the long ones were repeated in smaller groups)
3. `cat ../go.mod | head -30; java -version; ls /opt/vb2-tools`
4. `ls -d /usr/local/go /usr/lib/go*`; `ls -d` on the `fsnotify`, `docker`, `k8s.io` and `golang.org/toolchain*` directories of `/root/go/pkg/mod`; `grep -n` in
   fsnotify `backend_inotify.go` (and in Go source paths that did not exist)
5. `readlink -f "$(command -v go)"` (Go itself was not run); `sed -n` and `grep -n` in fsnotify `backend_inotify.go` and docker `stdcopy.go`,
   `container_logs.go`, `image_build.go`, `jsonmessage.go`
6. `cat VERSION`, `grep -n` and `sed -n` in the Go 1.27.5 source: `os/exec/exec.go`, `net/fd_*.go`, `encoding/csv/reader.go`
7. `mkdir -p models tmp`; `cat > models/*.tla`, `cat > models/run.sh`; `chmod +x run.sh`
8. `./run.sh` (first batch); `grep` and `tail` on `out/*.txt`
9. `sed -i` on `models/*.tla` to correct syntax; `grep -n` to check the edits
10. `./run.sh` (second batch, reported). For each model it runs:
    `java -Djava.io.tmpdir=$PWD/../tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 2 -metadir meta/<name> -config cfg/<name>.cfg <module>.tla`
11. `awk` and `grep` on `out/*.txt` to read the traces; `grep -n` in Go `encoding/json/encode.go`, `ls encoding/json`, `sed -n` in `os/exec_unix.go`
12. `rm -rf models/meta tmp && mkdir tmp`; `cat > REPORT.md`
13. `grep -c`, `rmdir tmp`, `ls` for the final check; `sed -i` so that `run.sh` creates `tmp` itself (not re-run after that)
