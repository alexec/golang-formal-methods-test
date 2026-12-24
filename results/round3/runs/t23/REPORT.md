# Audit of the Go workflow engine (`internal/`) with TLA+ / TLC

Method: I read the Go code, wrote small hand-made TLA+ models of the relevant step orders, and checked them
with TLC. No Go code was run and no production file was changed. The models are in `tla/*.tla`, the
configurations in `tla/cfg/`, the TLC logs with full traces in `tla/out/`. `tla/run.sh` repeats all checks.

What "confirmed" means here: the cited code has the behaviour by reading, and TLC gives a counterexample in a model
of those lines. Nothing was reproduced in a running program. A model is only as good as my translation; the
`Config`, `Completion`, `Waits` and `Skip` models are little more than transcriptions of a few lines, so for those the
code reading is the real evidence. "Control" means the same model with the proposed fix, for which TLC finds no error.
Whether a behaviour is *intended* is judged from the code comments and field docs; doubts are stated.

## 1. Confirmed: task lifecycle and probes

**1. A failed probe kills the service for good; it is not restarted, and the failure is lost.** High.
`internal/run.go:459-463, 472-475, 550-553`
- Expected: "A probe to check if the task is alive, it will be restarted if not" (`types/task.go:47`).
- Observed: the callback sets `failed` and calls `cancel()`. `p.Run` returns, `ctx.Err()` is `Canceled`, so line 551
  overwrites the phase with `cancelled` and returns before the restart and the `onFailure` hook.
- Input: a service with `livenessProbe: tcp://localhost:8080?period=1s&failureThreshold=1` whose port stops
  answering. With the default policy `Always` it stays dead and kit keeps running.
- With `restartPolicy: Never`: kit exits, but no node is `failed` any more, so `RunSubgraph` returns nil (success).
  If the main loop reads the pill only after line 551, kit does not exit at all.
- Evidence: `life_probe`, `live_report`, `live_hang` violated; controls `life_ok`, `live_report_ok`, `live_hang_ok` pass.

**2. A probe that fires during the 3 s restart delay cancels the restart.** High. `run.go:465, 477, 504-512`; `probe.go:20-59`
- Expected: a crashed service restarts after 3 s.
- Observed: the run's context stays live until line 509, so the probes keep running against the dead process. When the
  failure threshold is reached, `cancel()` makes `restart()` take `<-ctx.Done()`: no restart event is sent.
- Schedule: probe period 1 s, `failureThreshold: 1`; process crashes; about 1 s later the probe fails; restart lost.
  A slow `onFailure` hook (line 562) widens the window.
- Evidence: `life_restartwin`. It is separate from 1: here the process really crashed and a restart was already pending.

**3. Probes start before the task gets its semaphore (and before image pull/build).** Medium. `run.go:458-490`
- Expected: `initialDelaySeconds` counts "after the process has started" (`types/probe.go:17`).
- Observed: a task that is only queued can be marked `failed` and cancelled, or `running` if something else listens on the port.
- Input: `semaphores: {s: 1}`; two port services with `semaphore: s`. The first holds the seat; the second is failed by
  its default readiness probe after 20 failures at 5 s, about 100 s, without ever having started.
- Evidence: `life_sema`.

**4. A cancelled wait for a semaphore is reported as a task failure.** High. `run.go:484-487`
- Expected: cancellation gives `cancelled`, as at line 551.
- Observed: `sema.Acquire` returns the context error and the phase becomes `failed`.
- Schedule A: a job is queued for a semaphore and the user stops kit: "failed tasks: [...]", non-nil error.
- Schedule B: a watched file of the queued job changes. The old run sets `failed`; if the main loop reads the pill before
  the new run sets `waiting`, the job's default policy `Never` makes kit cancel the whole graph (lines 292-294).
- Evidence: `sema_stop`, `sema_watch`; controls pass.

**5. A late probe callback changes the status of the next run.** Medium (race). `probe.go:21-57`, `run.go:468-476`
- Observed: the context is checked only before the dial. Cancel run 1 during the dial/HTTP call, let run 2 set `waiting`,
  then the callback of run 1 sets `running` and queues the children (or sets `failed`), although run 2 has no process yet.
- Evidence: `stale_probe`; control (check the context again before the callback) passes.

**6. An HTTP probe has no timeout.** Medium. `probe.go:30`
- Observed: `http.Get` uses `http.DefaultClient` (no timeout, no context). A server that accepts and never answers blocks
  the probe loop for ever, so a hung service, the main case for a liveness probe, is never detected.
- Evidence: `wait_http_fixedFALSE` violates "the probe attempt ends"; `net/http/client.go:111`.

## 2. Confirmed: scheduling

**7. A service with a readiness probe but no ports counts as ready at once.** High. `run.go:492-498`
- Expected: children wait for `readinessProbe`.
- Observed: the test is `t.Ports != nil`, so the phase is set to `running` ("no ports to expose") and children are queued.
  When the probe later succeeds, line 471 queues them again; the generation is new, so they are cancelled and re-run.
- Input: `a: {sh: ..., readinessProbe: "http://localhost:8080/ready"}`, `c: {dependencies: a}`.
- Evidence: `disp_NoPorts` (early start), `disp_NoPorts_twice` (second start); the control passes for the early start.

**8. One failed readiness probe restarts all dependents.** High. `probe.go:45-57`, `run.go:469-471`
- Expected: failures below `failureThreshold` have no effect.
- Observed: one failure resets `successes` to 0; the next success reaches `successThreshold` (1) again, so the callback
  runs `queueChildren()`, which bumps `gen` and passes the `fresh` check. Running children are cancelled and restarted.
- Schedule: probe ok, child starts, one probe fails (default threshold 20), probe ok, child is killed and started again.
- Evidence: `disp_Flap`; control passes.

**9. A child with two parents runs twice when a parent has a lifecycle hook.** High. `run.go:558-562, 574, 430`
- Expected: "without this check a task with two parents can run twice" (`dispatch.go:12-15`) shows one run is intended.
- Observed: the phase is `succeeded` before the hook, but `gen` is increased after it. Another parent's event starts the
  child with the old `gen`; after the hook, the new `gen` makes the second event fresh, and the child runs again.
- Schedule: jobs A and B, child C; B has `onSuccess: notify` (5 s). B succeeds, A succeeds within the hook, C starts;
  the hook ends, C is cancelled and restarted (or repeated if already done). Without a hook the window is tiny but exists.
- Evidence: `disp_Hook`; control (phase and gen set together) passes.

**10. Children of a no-port service are run twice when the service exits 0.** Medium. `run.go:496-497, 574`
- Observed: `queueChildren()` runs at `running` and again after `succeeded`; the first child run is cancelled or repeated.
- Input: `a: {type: Service, restartPolicy: OnFailure, sh: "true"}`, `c: {dependencies: a}` (also a no-op service).
- Evidence: `disp_Exit0`; control passes. A ported service that became ready and then exits 0 has the same path.

**11. Children of an `Always` job are queued only after the restart event, and can starve.** High. `run.go:571-574`
- Expected: children are queued when the job succeeds.
- Observed: `restart()` blocks 3 s and sends the job's own event before the child events. The new run can set `waiting`
  before the main loop handles the child event, which is then dropped as blocked. This can happen in every cycle.
  At best the child is 3 s late.
- Schedule: `a: {sh: "true", restartPolicy: Always}`, `c: {dependencies: a}`; order: event a, run 2 `waiting`, event c blocked.
- Evidence: `always_starve` (lasso); control `always_ok` (children first) passes.

**12. A service that stalls while starting is treated as ready.** High. `verified/phase/phase.go:10-11`, `run.go:303-306`, `task_node.go:56-61`
- Expected: `starting` blocks dependents until the readiness probe succeeds.
- Observed: after `stalledTimeout` (30 s) without output `starting` becomes `stalled`. `Blocked` returns false for a stalled
  service and the pill logic counts it as complete, whatever the phase was before.
- Schedule: service A needs 60 s to start and is silent; job B ends after 40 s; C depends on both and starts at 40 s.
  Alone, A makes kit print "all requested tasks are running" on the next pill, or exit "successfully" (see 13).
- Evidence: `disp_Stall`, `done_stalled`; the dispatch control passes.

**13. Kit exits and kills a healthy service with `restartPolicy: OnFailure` or `Never`.** Medium. `run.go:303-322`
- Observed: a running service is complete, and because the policy is not `Always` it also leaves `pendingTasks`; kit
  prints "all requested tasks completed" and cancels everything as soon as the service is ready.
- Input: `kit web` with `web: {ports: 8080, restartPolicy: OnFailure, sh: server}`.
- Evidence: `done_service`; control passes. The intent is not documented, but these policies are unusable for a requested service.

**14. A directory in `watch` with `targets` gives stale skips.** High. `types/task.go:178-187, 201`
- Expected: skip only if the targets are newer than the watched files (`task.go:83`). `run.go:127-142` watches directories recursively.
- Observed: `Skip` uses the mtime of the directory itself, which does not change when an existing file in it is written.
- Input: `build: {watch: src, targets: bin/app, sh: make}`; build, edit `src/main.go`: the watcher re-runs the task and it is `skipped`.
- Evidence: `skip_dir`; control passes.

## 3. Confirmed: process handling

**15. The task process gets SIGKILL at once; the grace period is not used.** High. `proc/host.go:35, 57-62, 68-88`
- Expected: SIGTERM, then SIGKILL after `terminationGracePeriodSeconds` (default 3).
- Observed: `exec.CommandContext` installs `Cancel = Process.Kill`, which fires on the same context that starts `stop()`.
  The process is killed at the time SIGTERM is sent, so its cleanup does not run. This hits every stop and every watch re-run.
- Input: `sh: "trap 'sleep 1; echo bye' TERM; while :; do sleep 1; done"`, then stop kit.
- Evidence: `host_grace`; Go's `os/exec` source (`CommandContext`, `watchCtx`). Fix: `exec.Command`.

**16. Group members that survive SIGTERM are never killed once the leader has exited.** Medium. `proc/host.go:78-81`
- Observed: `<-exited` returns without the final group SIGKILL. `Wait` hides this if the survivor holds the output pipe,
  but not if it redirected its output.
- Input: `sh: "(trap '' TERM; while :; do sleep 1; done) >/dev/null 2>&1 & wait"`; stop or re-run: the subshell stays.
- Evidence: `host_survivor` (violated also without defect 15); control passes.

**17. The stop goroutine of an old container run can stop the new run.** High (race). `proc/container.go:190-195, 256-283`; `run.go:509-510`
- Observed: the goroutine is not ended when the container exits. `restart()` cancels the old context and queues the next run
  together. The old goroutine finds the container *by name* and stops it; the new run reuses the same name.
- Schedule: container exits; 3 s; cancel; old goroutine lists; new run calls `ContainerStart`; old goroutine calls `ContainerStop`.
- Evidence: `ctr_stop`; control passes.

**18. Kubernetes: the wait for deletion ignores cancellation and errors.** High. `proc/kubernetes.go:242-248`
- Observed: the loop ends only on NotFound. After cancellation `Get` returns a context error for ever, so `Run` never
  returns, `wg.Wait()` (`run.go:246`) blocks and kit cannot shut down. A lasting API error does the same.
- Input: a changed manifest whose old object has a finalizer; stop kit during the wait.
- Evidence: `wait_k8s_fixedFALSE`; control passes.

**19. Kubernetes: a Deployment/StatefulSet without `matchLabels` or template labels panics kit.** Medium. `kubernetes.go:188-192, 199-203`
- Observed: `NestedMap` returns a nil map and no error for a missing field; `labels[nameLabel] = ...` writes to a nil map.
  Expected: an error, or a new map. Input: a Deployment with only `spec.selector.matchExpressions`.
- Evidence: code reading plus the source of `NestedMap` in `apimachinery@v0.27.4`. Not modelled.

## 4. Confirmed: configuration handling

**20. A changed env value does not recreate the container.** High. `types/env_vars.go:35-41`, `proc/container.go:46-47, 65`
- Observed: the hash is taken from JSON in which each env value is masked as `***`. An old container is reused with the old value.
- Input: run `db: {image: x, env: {PASSWORD: a}}`, change to `b`, run again: the container still has `a`.
  In the same way spec-level `env`, `volumes` and envfile *contents* are not in the hash at all.
- Evidence: `cfg_EnvChangeSeen`.

**21. `Strings` JSON loses argument boundaries.** Medium. `types/strings.go:41-47`, `container.go:46-47`
- Observed: `Join(" ")` without quotes. `["x","y"]` and `["x y"]` give the same JSON, so the container hash is equal and
  a changed command is ignored; reading the JSON back gives other arguments (`["sh","-c","echo hi"]` becomes 4 items).
- Evidence: `cfg_ArgsChangeSeen`, `cfg_RoundTrip`.

**22. A number in `ports` is silently truncated, and is logged as port 0.** Low. `types/ports.go:31-34`, `run.go:331`
- `ports: 70000` becomes 4464 with no error (`uint16(i)`); negative numbers wrap too. Expected: an error, as for strings.
- `ports: 8080` leaves `HostPort` 0, and run.go prints `HostPort` and not `GetHostPort()`: `http://localhost:0`.
- Evidence: `cfg_PortKept`, `cfg_PrintedPortReal`.

**23. Probe durations below 1 s are changed.** Low. `types/probe.go:84-87, 123-135`
- `?period=500ms` becomes 0 and then the default 5 s; 1500ms becomes 1 s; `initialDelay=0s` becomes one period. Bad
  numbers and durations are ignored without an error. Evidence: `cfg_PeriodKept`.

**24. `imagePullPolicy: IfNotPresent` always pulls when no container exists.** Medium. `container.go:97`
- Only `Never` is tested. A local-only image with `IfNotPresent` fails with "failed to pull image".
  Expected per `task.go:45`: no pull if present. Evidence: `cfg_IfNotPresentHonoured`.

**25. Command strings: double spaces and empty/null values.** Low. `strings.go:24-37`
- `command: "x  y"` gives an empty argument (`cfg_NoEmptyArg`). By reading only: `""` or a null (an empty `dependencies:` key)
  gives an EOF error, because `encoding/json` calls `UnmarshalJSON` for null; and only the first line of a multi-line string is used.

**26. The working directory of a container is used as a host path.** Medium. `types/task.go:153, 180, 191`, `run.go:122`
- `workingDir` is "in the container" for image tasks, but `envfile`, `watch` and `targets` are joined to it on the host.
- Input: `{image: x, workingDir: /app, envfile: [.env]}` opens `/app/.env` on the host and the task fails. Code reading only.

**27. A rebuilt image is not used if the container exists.** Medium. `container.go:78-80`
- For an image directory with a Dockerfile, the hash covers only the task definition and the exited container is not removed.
  After a source change (including a `watch` re-run) the build is skipped and the old container starts. Code reading only.

## 5. Confirmed: UI server

**28. `/events` hangs with more than 100 tasks.** Low. `server.go:72-78`
- The snapshot is sent into a channel of 100 before anything reads it. Task 101 blocks the handler for ever.
- Evidence: `wait_sse_fixedFALSE` with 101 nodes; `sse_100_nodes` passes.

**29. Following a log stops after a task restart.** Low. `server.go:119-149`, `run.go:514`
- `os.Create` truncates the file, but the reader keeps its old offset and shows nothing until the new file is longer;
  then it starts in the middle. Code reading only.

## 6. Hypotheses (not confirmed)

- H1. `log: /dev/null` (suggested in `task.go:41`) makes a task with output fail: `file.Sync()` (`run.go:536`) should return EINVAL
  there on Linux and the writer returns that error to `os/exec`. Likely, but depends on kernel behaviour I did not test.
- H2. `tty: true`: Docker sends a raw stream for TTY containers, `stdcopy.StdCopy` (`container.go:206`) then fails on the header and logs are lost.
- H3. Watch: nobody reads `watcher.Errors` (`run.go:155-179`). In the pinned fsnotify, `sendError` blocks until it is read, so one queue
  overflow would end watching. Editors that save by rename would also lose the watch on a single file.
- H4. If the context is cancelled while `ContainerStart` is in flight (`container.go:187-195`), the daemon may start the container but no stop goroutine exists.
- H5. A skipped task with policy `Always` (each ported service by default) never leaves `pendingTasks` (`run.go:311`), so kit waits for ever if all
  requested tasks are skipped. `done_skipped` shows the behaviour; the comment at line 280 says kit can exit, but the intent is not certain.
- H6. After SIGINT `hookCtx` is cancelled too (`run.go:189`), so a graph `onFailure` hook chosen by `ForGraph` cannot run. Perhaps intended.
- H7. `net.Dial` connections in the TCP probe are not closed (`probe.go:27`); they stay open until garbage collection.
- H8. `Envfile` is a new type on `Strings` and has no `UnmarshalJSON` (`envfile.go:10`), so `envfile: .env` as a plain string is rejected. Lists work.
- H9. Pod log and port-forward checks use `Load` then `Store` (`kubernetes.go:306-310, 346-350`), so two pod events can start both twice.
- H10. The last output line without a newline is never printed to the console (`log_writer.go:25-32`); it is in the log file.

## 7. Limits

- Time box 30 minutes. Models are small (1-3 runs, 1-2 parents, 1 child) and abstract time to event order.
- No model of the whole engine was made, so interactions between findings are not covered. Docker and Kubernetes behaviour is
  assumed from their APIs and client sources.
- Checked by reading with no defect found: cycle detection, `Subgraph`, `Fresh`/`record` apart from item 9, the mutex/semaphore lock order,
  draining of events at shutdown, and hook choice.

## 8. Commands

Working directory `/home/user/w-1273e365` unless shown. The harness also stored three large outputs of the first
reading commands in its own directory outside this one; I did not open those files and read the sources again instead.

1. `cat TASK.md; ls -laR . | head -80`
2. In `internal/`: `cat -n run.go dag.go; for f in dispatch task_node probe log_writer func_writer; do echo "== $f"; cat -n $f.go; done`
3. In `internal/`: `for f in types/*.go util/*.go; do echo "== $f"; cat -n $f; done`
4. In `internal/`: `find verified -type f; for f in proc/*.go server.go $(find verified -name '*.go'); do echo "== $f"; cat -n $f; done`
5. File reader tool (no shell): `internal/run.go`, `internal/proc/container.go`, `internal/proc/kubernetes.go`
6. In `internal/`: `for f in dag dispatch task_node probe log_writer func_writer; do echo "== $f"; cat -n $f.go; done`
7. In `internal/`: `for f in types/[e-o]*.go util/*.go; do echo "== $f"; cat -n $f; done`
8. In `internal/`: `for f in types/p*.go types/s*.go types/v*.go types/w*.go types/tc*.go types/tasks.go types/task_type.go; do echo "== $f"; cat -n $f; done`
9. In `internal/`: `for f in types/task.go server.go $(find verified -name '*.go') proc/host.go proc/noop.go proc/proc.go; do echo "== $f"; cat -n $f; done`
10. `grep -nE '^go |toolchain|fsnotify|apimachinery|docker/docker ' go.mod; which go java; ls /opt/vb2-tools; M=$(ls -d /root/go/pkg/mod); echo "mod=$M"; ls $M/github.com/fsnotify $M/k8s.io; ls -d /usr/local/go/src/os/exec; date`
11. Library sources, read only (module cache and Go installation): `sed -n` for `NestedMap`, `nestedMapNoCopy` (apimachinery `unstructured/helpers.go`);
    `grep -n 'sendError' -A12` (fsnotify `backend_inotify.go`); `sed -n` for `CommandContext`, `watchCtx`, `Start` (`os/exec/exec.go`), `indirect`
    (`encoding/json/decode.go`), `FindProcess`/`findProcess`, `pidSignal`, `signal` (`os/exec_unix.go`), `StdCopy` (docker `stdcopy.go`), `Sync` (`os/file_posix.go`);
    `grep -n 'DefaultClient = '` (`net/http/client.go`)
12. `mkdir -p tla/tmp && cd tla`; `cat > <file> <<'E'` for the 12 `.tla` files and `run.sh`; `chmod +x run.sh`; `time ./run.sh; date`
13. `run.sh` calls this once for each check (names and logs in `tla/out/`):
    `java -Djava.io.tmpdir=$PWD/tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -deadlock -metadir tmp/<name> -config cfg/<name>.cfg <Module>`
14. In `tla/`: `for f in <15 log names>; do grep/sed/tr on out/$f.log; done` (print traces); `grep -h 'distinct states found' out/*_ok.log out/wait*TRUE.log | sort | uniq -c`; `rm -rf tmp; ls`
15. `cat > REPORT.md <<'E'` (this file), then `ls -la . tla; ls tla/*.tla | wc -l; wc -l REPORT.md`
