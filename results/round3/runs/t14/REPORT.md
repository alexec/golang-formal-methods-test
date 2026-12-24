# Audit of `internal/` with TLA+ / TLC

## Method and limits

I read all Go files under `internal/`, wrote 16 small TLA+ modules (`tla/*.tla`) and checked them with TLC.
**No Go code was run.** Evidence is of two kinds:

- **TLC**: a model transcribed by hand from the cited lines violates a property, and (except where noted) the same model
  with only the suspect step changed (`Fixed=TRUE`) passes. This proves the schedule in the model. That the model matches
  the code rests on my reading. The models are small and local, not one model of the whole engine.
- **Source**: follows directly from the cited lines, plus library source in the module cache where stated. Not modelled.

`tla/results.txt` has one line per check (54 checks). Traces are in `tla/logs/<label>.log`. In `Config.tla` the "models" are
transcribed pure functions, so TLC only evaluates them on the given input; there is no separate control except `Sanity`.

Severity is my judgement. Section A is confirmed in the sense above. Section B is hypotheses.

## A. Confirmed findings

### High

**A1. Dropping "implied" edges lets a task run while a declared dependency is not complete** - `run.go:87-92`, `dag.go:80-87`
- Input: `b: {dependencies: a}`, `c: {dependencies: [a, b]}`, `a` has `watch`.
- Schedule: a succeeds; b runs; a watched file of a changes, so a re-runs; b succeeds and queues c.
- Expected: c is blocked, because it declares a and a is `running` (`run.go:350`). Observed: `subgraph.Parents["c"]` is only `[b]`,
  so c starts while a runs. The same happens if a has failed (non-`Never` policy), or if c's own watch fires during a's re-run.
  Reachability is only equivalent for the first pass; readiness is not transitive once tasks re-run.
- TLC: `reduction-bug` violated (8 states); `reduction-ctl` (all declared edges kept) passes.

**A2. `stalledFrom` survives later status changes, so output restores an obsolete phase** - `task_node.go:44-49, 66-75`; `run.go:522-530`
- `setStatus` does not clear `stalledFrom`, and `unstall` does not check that the phase is still `stalled`.
- Job schedule: `sh: sleep 40`, `onSuccess` hook that prints, one dependent. After 30 s the job is `stalled`
  (`stalledFrom=running`). It exits silently: `succeeded`. The hook writes to the same `out` (`run.go:561`), so `unstall` sets `running`.
  Expected `succeeded`; observed `running` for ever. The dependent is blocked by a "running" job and kit never completes.
- Service schedule: starting -> stalled -> readiness succeeds (`running`) -> next output line sets `starting`. The probe calls back only
  when the counter equals the threshold, so the service stays "not ready" and blocks later child starts.
- TLC: `stalljob-bug`, `stallsvc-bug` violated; both controls pass.

**A3. Lifecycle hook with the same mutex as its task deadlocks kit** - `run.go:447-453, 561, 601-605`
- Input: `a: {sh: "true", mutex: db, lifecycle: {onSuccess: h}}`, `h: {sh: "true", mutex: db}`.
- Expected: h runs. Observed: a's goroutine still holds `db` (deferred unlock) and locks it again. `sync.Mutex` is not re-entrant.
  a's children never start. Ctrl-C does not help: `mu.Lock()` ignores contexts and `wg.Wait()` (line 245) waits for a.
- TLC: `hookmutex-bug` deadlock (3 states). Control (release before hook) and `hookmutex-otherkey` pass.
- By reading only: tasks and hooks that use two mutexes in opposite order can also deadlock (ABBA).

**A4. A failed liveness/readiness probe ends as `cancelled`: no restart, and the failure is lost** - `run.go:470-486, 547-552`
- The callback sets `failed` and calls `cancel()`. `Run` then returns, line 549 sees `context.Canceled`, overwrites the phase with
  `cancelled` and returns before the restart and the `onFailure` hook.
- Input 1: service, default policy `Always`, liveness probe reaches `failureThreshold`. Expected: restart (documented at
  `types/task.go:47`). Observed: it stays `cancelled`.
- Input 2: same with `restartPolicy: Never`. Main sees `failed` and stops kit, but by the summary (`run.go:250-275`) the phase is
  `cancelled`, so `RunSubgraph` returns nil. Expected: a "failed tasks" error.
- TLC: `proberestart-bug`, `probenever-bug` violated; controls pass.

**A5. A probe failure during the 3 s restart delay cancels the restart** - `run.go:503-511, 470-488`; `probe.go:20-59`
- The probe loop goes on after the process exits, since its ctx is still live. Input: service with
  `livenessProbe: tcp://localhost:8080?period=1s&failureThreshold=1`, policy `Always`; the process crashes.
- Schedule: phase `failed`, `restart()` waits 3 s, the probe fails, `cancel()`, `restart` takes `<-ctx.Done()`.
- Expected: restart after 3 s. Observed: never restarted. With default thresholds it needs earlier accumulated failures or a slow hook.
- TLC: `probecrash-bug` violated; control passes.

**A6. Host processes get no termination grace period, and descendants can outlive the run** - `proc/host.go:35, 56-62, 65-81`
- `exec.CommandContext` sends SIGKILL to the leader as soon as ctx is done (its default `Cancel` is `Process.Kill`, checked in
  `os/exec/exec.go:501`). This races with the group SIGTERM from `stop`.
- Input: any host service with a SIGTERM handler, `terminationGracePeriodSeconds: 30`; press Ctrl-C or change a watched file.
  Expected: up to 30 s to exit. Observed: leader killed at once.
- Second effect: if a descendant ignores SIGTERM and does not hold the output pipes (`sh: "server >/dev/null 2>&1 & wait"`), `Wait`
  returns at once. A re-run then starts beside the old descendant (e.g. port conflict); on shutdown kit can exit before the delayed
  group SIGKILL, which leaves an orphan.
- TLC: `grace-bug`, `orphan-bug` violated; controls pass.

**A7. Re-running a task that waits for a semaphore can stop all of kit** - `run.go:459-462, 290-294`
- Input: job b (default policy `Never`) with `semaphore: s` (1 seat, held by a) and `watch`. A watched file changes while b waits.
- `doCancel` makes `Acquire` return `context.Canceled`; the code sets `failed` instead of `cancelled`. If main handles the pill before
  the new run sets `waiting`, it logs "exiting because task failed" and cancels everything. Expected: b just waits again.
- By reading: Ctrl-C while b waits also reports b as failed and runs the graph `onFailure` hook, though `hook.go:18` says an
  interrupt runs no hook.
- TLC: `sema-bug` violated; control passes.

**A8. Service with a readiness probe but no ports releases its children at once** - `run.go:491-497`
- Input: `api: {sh: ..., readinessProbe: "http://localhost:8080/ready"}` with a dependent. `GetType()` makes this a service.
- Expected: children wait for the probe. Observed: `t.Ports == nil`, so it is `running` and children are queued before any probe. When the
  probe succeeds, they are queued again with a new gen, so they are cancelled and restarted.
- TLC: `portless-bug` violated in the initial state; control passes.

**A9. Kubernetes delete-wait loop never ends after cancellation** - `proc/kubernetes.go:242-248`
- The loop leaves only on `IsNotFound`. After ctx is cancelled every `Get(ctx)` returns the context error.
- Input: changed manifest whose object is slow to delete (finalizer); press Ctrl-C while kit waits. Expected: exit. Observed: `Run` never
  returns, `wg.Wait()` hangs. Any other permanent `Get` error also loops for ever.
- TLC: `k8sdel-bug` violates `ctx ~> out`; control passes.

**A10. `log: /dev/null` makes a task with output fail** - `run.go:531-538, 541-542`
- The documentation at `types/task.go:41` allows `/dev/null`. The writer calls `file.Sync()` after each write. fsync(2) returns EINVAL for
  special files without sync support, the writer returns that error, and `cmd.Wait` returns the copy error.
- Input: `{sh: "echo hi", log: /dev/null}`. Expected `succeeded`; observed `failed`. `/dev/stdout` on a terminal or pipe is the same.
- Evidence: Source plus documented Linux behaviour. I did not run it.

### Medium

**A11. A child of two parents can still run twice** - `run.go:557-573, 428-429`; `dispatch.go:16`
- `succeeded` is published before `nextGen()`, and the lifecycle hook runs in between.
- Schedule: a succeeds and queues c. b becomes `succeeded` and its hook runs. Main handles a's event: nothing blocks, c starts with b's gen 0.
  b then increments its gen and queues c: "fresh", so c is cancelled and started again.
- Expected: one run (the purpose of `dispatches`), after b's hook. Observed: two starts. A slow `onSuccess` on b makes it very likely.
- TLC: `gen-bug` violated (`runs=2`); control (gen incremented with the phase) passes.

**A12. One failed probe poll restarts all children** - `probe.go:45-57`, `run.go:480-482`
- `successes` resets on any failure, so it reaches the threshold again after a single blip below `failureThreshold`.
- Input: defaults (1 success / 20 failures), polls ok, fail, ok. Expected: no transition, the service was never "failed".
  Observed: the ready callback fires again, gen increases, and running children are cancelled and restarted.
- TLC: `blip-bug` violated; control passes.

**A13. `restartPolicy: Always` job queues its children after its own restart** - `run.go:570-573`
- `restart()` sleeps 3 s and sends the restart event before `queueChildren()`. Expected: children are queued on success.
  Observed: always at least 3 s late. If the new run sets `waiting` before main handles the child event, the event is dropped as blocked. This
  race recurs in every cycle.
- TLC: `always-bug` violated; control (queue first) passes.

**A14. A cancelled run that waits for a mutex continues when it gets it** - `run.go:447-453, 491-497`
- There is no ctx check after `mu.Lock()`. Input: service without ports, `mutex: m` held by another task, `watch`; a file changes while it waits.
- Observed: on acquiring m the old run sets `running` and queues children, though its process cannot start. A child can start with no
  parent process. Expected: the superseded run ends quietly.
- TLC: `mutexwait-bug` violated; control passes.

**A15. The old run's delayed container stop can stop the restarted container** - `proc/container.go:190-195, 256-283`
- The stop goroutine waits for ctx and then finds the container **by name**. On restart, `run.go:508-509` cancels the old ctx and at once
  queues the new run, which reuses the same container (lines 61-79, 177-189).
- Schedule: container service exits; 3 s later `cancel()`; new run starts the container; the old `stop` lists, finds and stops it.
  Expected: only the old instance is stopped.
- TLC: `ctrstop-bug` violated; control passes. The window is a few Docker API calls, so it is intermittent.

**A16. A stale probe result is applied to a newer run** - `probe.go:20-57`, `run.go:479-486`
- ctx is checked before the dial but not after it. Schedule: the old probe dials; the task re-runs and sets `starting`; the old callback sets
  `running` and queues children. Expected: result discarded. With a failing poll it sets `failed` instead, which stops kit under policy `Never`.
- TLC: `staleprobe-bug` violated; control passes.

**A17. Container config hash ignores workflow-level settings and content** - `proc/container.go:46-47, 65, 78-79`
- Input: run once, change workflow `env` (or `envfile` contents, or a volume `hostPath`), run again. Expected: new environment. Observed: same
  hash (only `c.Task`), the existing container is started with the old one. A changed Dockerfile build context is also not rebuilt.
- TLC: `cfg-SpecEnvHash` (evaluation of the hash input).

**A18. New directories can stay unwatched** - `run.go:162-181`
- `watcher.Add` runs inside the debounced callback, which any event in the next 100 ms cancels.
- Input: `mkdir src/new` and a write to `src/x` within 100 ms. Observed: `src/new` is never watched, later edits there do not re-run the task.
  By reading: `mkdir -p a/b` watches only `a`, as the callback does not walk the tree.
- TLC: `debounce-bug` violated; control passes.

**A19. Documented lower-case `type` values are accepted but not recognised** - `types/task.go:16-33, 37, 222-231`; `types/task_type.go`; `run.go:491`
- The field documentation says `"service" or "job"`; the constants are `Service`, `Job`; `Validate` does not check.
- Input `type: service`: treated as a job with policy `Never`, so its children are not queued while it runs.
  Input `type: job`: `Blocked` gets `isJob=false`, so a running job does not block a child (for example on a watch event).
- TLC: `cfg-LowerService`, `cfg-LowerJobBlocks`.

**A20. An empty probe panics kit** - `probe.go:41-42`; `types/probe.go:27-47`; `types/task.go:17`
- Input: `livenessProbe: {}` or `{periodSeconds: 5}`. Expected: validation error. Observed: `panic("probe not supported")` in a goroutine after
  the first delay. The process dies; host tasks are in their own process groups and are not stopped. Evidence: Source.

**A21. HTTP probes have no timeout** - `probe.go:30`
- Input: server that accepts the connection but never answers. Expected: failure is counted. Observed: `http.Get` uses `http.DefaultClient`, which
  has no timeout, so the loop blocks and a hung service is never detected. Evidence: Source.

**A22. Manifests without `matchLabels` or template labels panic kit** - `proc/kubernetes.go:188-192, 199-203`
- `NestedMap` returns a nil map when the field is absent (checked in the module cache), then the code assigns to it.
- Input: a valid Deployment whose selector has only `matchExpressions`. Expected: apply or error. Observed: "assignment to entry in nil map". Evidence: Source.

**A23. `tty: true` container output is lost** - `proc/container.go:166, 206`
- Docker does not multiplex TTY logs (`client/container_logs.go` documents this) but the code always uses `stdcopy.StdCopy`, which reports
  "Unrecognized input header". Input: `{image: alpine, tty: true, command: "echo hi"}`. Expected `hi`; observed a log error. Evidence: Source.

**A24. UI blocks with more than 100 tasks** - `server.go:72-77`
- The handler puts every node in a channel of capacity 100 before it starts to read. Input: 101 tasks, open `/events`.
  Expected: initial states. Observed: the handler blocks for ever and sends nothing.
- TLC: `events101` deadlock; `events100` passes.

### Low

| # | Location | Input | Expected | Observed | Evidence |
|---|---|---|---|---|---|
| A25 | `types/ports.go:31-34` | `ports: 70000` | range error | `uint16` wraps to 4464 | TLC `cfg-PortRange` |
| A26 | `run.go:330` | `ports: 8080` (integer) | `http://localhost:8080` | prints `http://localhost:0`; uses `HostPort`, not `GetHostPort()` | TLC `cfg-PrintedPort` |
| A27 | `types/probe.go:84-87` | `?period=500ms` | 500 ms or an error | truncates to 0, so the default 5 s; malformed values are also ignored silently | TLC `cfg-SubSecond` |
| A28 | `types/strings.go:28-36` | `command: "a  b"` (two spaces) | `[a, b]` | `[a, "", b]` | TLC `cfg-CsvSpaces` |
| A29 | `types/strings.go:30` | `command` with a second line | both lines or an error | only the first record is read, the rest is dropped | TLC `cfg-CsvLines` |
| A30 | `proc/container.go:233` | `ports: "80:8080 80:8081"` | both host ports | only the last binding is kept | TLC `cfg-TwoHostPorts` |
| A31 | `log_writer.go:25-32` | `printf foo` | `foo` on the console | text after the last newline is never flushed (it is in the log file) | TLC `cfg-LastLine` |
| A32 | `proc/kubernetes.go:301-311, 344-351` | two pod updates close together | one log tail / port-forward | `Load` then `Store` is not atomic, so two can start | TLC `podonce-bug`, control passes |
| A33 | `proc/kubernetes.go:139-155` | YAML ending in `---`, or a comment-only document | skipped | empty object; "groupVersion shouldn't be empty" | Source, client-go checked |
| A34 | `server.go:171-173` | UI port already in use | an error and orderly stop | `panic` in a goroutine; started host tasks are left running | Source |
| A35 | `probe.go:27` | any TCP probe | connection closed | never closed explicitly; released only by the `netFD` finalizer at GC, so a bounded leak that also holds server connections open | Source |

## B. Hypotheses (not confirmed)

- **B1** `run.go:308-321`: a service with `restartPolicy: Never` or `OnFailure` counts as finished once ready, so kit exits and stops it. The code clearly does this; whether it is intended is unclear.
- **B2** `run.go:147-150, 164-172`: editors that save by rename may end the watch on a single file; only Write and Create are handled.
- **B3** `run.go:159-182`: `watcher.Errors` is not read. In the pinned fsnotify, `sendError` blocks until it is read or the watcher closes, so one inotify overflow could stop that watcher for good.
- **B4** `proc/host.go:56-61, 75-76`: SIGKILL goes to the group id after the grace period even if the process ended normally; the id might have been reused.
- **B5** `proc/container.go:88-96, 141`: build and pull errors arrive inside the response stream, which is only copied to the output. A failed build could then use an older image with the same tag.
- **B6** `proc/container.go:187-195`: if ctx is cancelled during `ContainerStart`, the container may have started but no stop goroutine exists.
- **B7** `proc/container.go:200`: `Since` is taken after the start, so the first output may be missed.
- **B8** `types/envfile.go:10`: `Envfile` is a new type and does not inherit `Strings.UnmarshalJSON`, so `envfile: .env` (a scalar) should be rejected, unlike other `Strings` fields. The intended format is not clear.
- **B9** `types/envfile.go:33-39`: quotes and `export ` are kept literally.
- **B10** `run.go:600-607`: hooks ignore the hook task's `semaphore`. The comment mentions only the mutex.
- **B11** `server.go:119-149`: a re-run truncates the log file while `/logs` keeps its old offset, so tailing may stop. Lines over 64 KiB end the stream.
- **B12** `proc/kubernetes.go:131-151`: documents are sorted within a file only, so a Namespace in a later file is applied too late.

## C. Checked, no defect found

`findCycle`, `Subgraph`, `IndexEq`, `ForTask`, `ForGraph`, `Blocked` for the documented values, `Task.Skip`/`modTime`, and serialisation of two runs of one task by `node.mu`. By reading only, not by TLC.

## D. Files created

`REPORT.md`; `tla/*.tla` (models), `tla/run.sh`, `tla/all.sh` (runner), `tla/results.txt`, `tla/logs/` (configs and TLC output). No production file was changed.
Re-run everything with `bash tla/all.sh`.

## E. Commands run

Working directory is this directory unless stated. The first reads of `types/` and `proc/` (4, 5) were cut short by the tool, so they were repeated in parts.
The tool harness saved the full output of both outside this directory by itself; I did not open those files.

1. `cat TASK.md && ls -laR . | head -100`
2. `date -u && cat -n run.go` (in `internal`)
3. `for f in dag.go dispatch.go task_node.go probe.go log_writer.go func_writer.go color.go terminal.go server.go util/*.go verified/*/*.go; do echo ...; cat -n $f; done`
4. `for f in types/*.go; do echo ...; cat -n $f; done`
5. `for f in proc/*.go; do echo ...; cat -n $f; done`
6. `for f in types/{env_vars,envfile,environ,host_path,http_get_action,lifecycle,metadata,named_task,port,ports,probe,spec,strings}.go; do ...; cat -n $f; done`
7. `for f in types/{task,task_type,tasks,tcp_socket_action,volume,volume_mount,workflow,workflow_v1}.go; do ...; cat -n $f; done`
8. `for f in proc/{container,host,proc,noop}.go; do ...; cat -n $f; done`
9. `cat -n proc/kubernetes.go; ls -la /opt/vb2-tools/; java -version`
10. `grep -nE '^go |^toolchain|fsnotify|x/sync|docker/docker |client-go' go.mod`; `ls` of `/root/go/pkg/mod` and its `github.com/docker`, `github.com/fsnotify`, `k8s.io`, `golang.org/x` directories; `ls` and `grep -n 'func CommandContext' -A22` on `/usr/local/go/src/os/exec/exec.go`
11. `sed`/`grep` on library source: `x/sync` `semaphore.go`; fsnotify `backend_inotify.go`; client-go `discovery_client.go`; apimachinery `unstructured/helpers.go`; docker `container_logs.go`, `stdcopy.go`; Go `net/*.go`, `net/http/client.go`, `os/exec/exec.go`, `os/file_posix.go`, `encoding/json/decode.go`; `date -u`
12. `mkdir -p tla/tmp`; `cat >` heredocs for the models, `run.sh` and `all.sh`; `time bash all.sh`
13. `date -u; grep -nE ... tmp/{reduction,gen,podonce}-bug.log` (three models had syntax errors)
14. `sed -i 's/=<</= <</g' Reduction.tla Gen.tla`; `sed -i 's/EXTENDS FiniteSets/EXTENDS Naturals, FiniteSets/' PodOnce.tla`; `time bash all.sh > results.txt`; `grep` and `wc -l` on `results.txt`; `sed`/`grep` to print nine traces
15. `rm -rf tla/tmp/*.d; mv tla/tmp tla/logs`; `sed -i` on `tla/run.sh` for the new path; `find tla -name '*TTrace*' -delete`; `cat > REPORT.md`
16. Final check: `bash tla/all.sh > tla/results.txt`; `grep -c` on it; `rm -rf tla/logs/*.d`; `find . -newer TASK.md -type f`; `date -u`
17. `sed -i` and a short `python3` edit of `REPORT.md` to correct this section, then `grep`/`tail` to check it

For each of the 54 checks `run.sh` ran (`-deadlock` omitted for deadlock checks):
`java -Djava.io.tmpdir=<this dir>/tla/logs -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir logs/<label>.d -config logs/<label>.cfg <Module>.tla`
(the directory was named `tla/tmp` in the first two passes).
