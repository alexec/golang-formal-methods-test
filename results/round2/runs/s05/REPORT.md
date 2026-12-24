# Audit: scheduler and port parsing

Technique: manual code review only. No project code, tests or models were run, and no tests were added.
"Confirmed" therefore means the faulty path was traced through the source (and, where stated, the
library source), **not** that it was reproduced. Paths are relative to `internal/`. Schedules marked
*race* need a particular interleaving; the others are deterministic. Production files were not changed.

## Summary

| # | Severity | Location | Defect |
|---|---|---|---|
| S1 | High | `dag.go:68-74` | Cycles with no root node are not detected; the run hangs |
| S2 | High | `run.go:535-542` | Semaphore permit is leaked on cancellation |
| S3 | High | `run.go:446-448` | Cancelling a semaphore wait is recorded as "failed" |
| S4 | High | `run.go:455-475,535-538` | A task that fails a probe is never restarted, and its failure is hidden |
| S5 | High | `probe.go:45-57` | One transient readiness failure re-runs all dependants |
| S6 | High | `run.go:478-483` | Readiness probe is ignored for gating when a service has no ports |
| S7 | High | `verified/phase/phase.go:10`, `run.go:294` | A service that stalls while starting counts as ready |
| S8 | Medium | `task_node.go:71` | `unstall` never restores "starting" |
| S9 | High | `run.go:294-312` | A service with a non-Always policy is killed when it becomes ready |
| S10 | Medium | `run.go:552-556` | Restart is waited for before children are queued |
| S11 | Medium | `run.go:552/556,467/468,428/429` | Phase and gen are not published together, so a child runs twice (*race*) |
| S12 | Medium | `run.go:368,377-381` | A run waiting for the node lock cannot be cancelled |
| S13 | Medium | `types/task.go:37,202-210` | Documented lowercase `type: service` is mishandled |
| S14 | High | `types/task.go:177-185` | `Skip` checks only the mtime of a watched directory itself |
| S15 | Medium | `run.go:140-176` | Watch on a single file is lost after an atomic save |
| S16 | Medium | `run.go:152-177` | Watcher errors are never read, so the watcher can block for ever |
| S17 | Medium | `probe.go:30` | HTTP probe has no timeout or context |
| S18 | Medium | `proc/host.go:35,56-61` | Grace period is defeated by an immediate SIGKILL |
| S19 | Medium | `proc/container.go:190-195` | Old stop goroutine can stop the restarted container (*race*) |
| P1 | High | `types/ports.go:31-34` | Out-of-range integer ports wrap silently |
| P2 | Medium | `types/ports.go:31-34` | `ports: null` becomes port 0 and makes the task a service |
| P3 | High | `types/task.go:111` | Default readiness probe uses the container port, not the host port |
| P4 | Low | `run.go:321` | Prints `http://localhost:0` when the host port is defaulted |
| P5 | Medium | `proc/container.go:233`, `types/ports.go:62` | Second mapping of one container port overwrites the first |
| P6 | Medium | `types/probe.go:68,91-94`, `types/http_get_action.go:30` | Invalid probe ports are silently replaced |
| P7 | Low | `types/port.go:31-34` | Integers are rejected inside a port list |

## Confirmed findings: scheduler

### S1. Rootless dependency cycles are not detected
- **Input:** tasks `a` (dependencies: b) and `b` (dependencies: a); run `a`. A self-dependency `a -> a` does the same.
- **Expected:** `dependency cycle detected: ...`.
- **Observed:** `RunSubgraph` waits until it is interrupted.
- **Evidence:** `findCycle` starts a visit only if `len(d.Parents[name]) == 0`. In a pure cycle every node has
  a parent, so nothing is visited and it returns nil. `run.go:92-96` then queues no root, and the loop at 219
  receives no event. Cycles reachable from a root are detected.

### S2. Semaphore permit leaked on cancellation
- **Input:** `semaphores: {s: 1}`; a watched service `a` with `semaphore: s`. Start it, then edit a watched file.
- **Expected:** the old run returns its permit and the new run starts.
- **Observed:** the new run stays in "waiting for semaphore" for ever, as does any other user of `s`.
- **Evidence:** acquired at 446. After `p.Run`, the cancelled branch (535-538) returns before the only `Release`
  (541). The log-file error return (500-503) leaks as well. The mutex uses `defer` (439); the semaphore does not.
  Every watch re-run, parent-triggered re-run or probe failure loses one permit.

### S3. Cancelled semaphore wait becomes a task failure
- **Schedule A (deterministic):** `s: 1`, job `a` holds it, job `b` waits. Press Ctrl-C. `b` is set to "failed", so
  shutdown returns `failed tasks: [b]` (249-264) though `b` never ran.
- **Schedule B (*race*):** `b` is a watched job (default policy Never) and a watched file changes while it waits.
  `doCancel` (368) makes `Acquire` return `context.Canceled`; 447 sets "failed" and sends a poison pill. If the main
  loop handles the pill before the replacement run sets "waiting" (413), lines 283-286 cancel the whole workflow.
- **Expected:** "cancelled", as at 535-536.
- **Evidence:** 446-448 do not distinguish cancellation; `semaphore.Acquire` returns `ctx.Err()` when cancelled.

### S4. Probe failure never restarts the task and hides the failure
- **Input:** a service with default restart policy (Always) and `livenessProbe: tcp://localhost:8080?failureThreshold=1`;
  the process keeps running but closes its port.
- **Expected:** a restart. `types/task.go:47` says "it will be restarted if not" alive.
- **Observed:** the process is killed, the phase becomes "cancelled", and nothing restarts it.
- **Evidence:** the callback sets "failed" and calls `cancel()` (458-459, 470-471). `p.Run` returns, and 535 sees a
  cancelled context, sets "cancelled" and returns before the restart code (544-548). At shutdown "cancelled" is not
  a failure, so the result can be nil. With policy Never, the workflow also exits only if the main loop reads the
  phase before it is overwritten.

### S5. One transient readiness failure re-runs dependants
- **Input:** service `db` with a readiness probe and default thresholds (success 1, failure 20); job `migrate` depends
  on it. Probe results: ok, ok, one failure, ok.
- **Expected:** no transition, because 20 consecutive failures were not reached.
- **Observed:** `migrate` runs again, or is cancelled and restarted if still running.
- **Evidence:** a single failure sets `successes = 0`; the next success makes it 1, equal to the threshold, so
  `callback(true)` fires again. `readyFunc` calls `queueChildren`, which increments gen (`run.go:416`), so
  `dispatches.fresh` accepts the child event and 368 cancels the current child. `probeLoop` keeps no ready/failed state.

### S6. Readiness probe does not gate a service without ports
- **Input:** service `api` with `sh: ./api`, `readinessProbe: http://localhost:8080/ready`, no `ports`; `test` depends on it.
- **Expected:** `test` starts after the probe succeeds.
- **Observed:** `test` starts at once. When the probe later succeeds, `test` is started a second time.
- **Evidence:** `GetType` returns Service because of the probe. 478 tests only `t.Ports != nil`, so 481-482 set
  "running" and queue children. The probe started at 474 calls `queueChildren` again, with a new gen.

### S7. A service that stalls while starting counts as ready
- **Input:** service `a` (port 8080) is silent and not listening for 40 s; job `b` finishes at 35 s; `c` depends on both.
- **Expected:** `c` waits until `a` is ready.
- **Observed:** `c` starts at 35 s, then is restarted when `a` becomes ready.
- **Evidence:** `markStalled` changes "starting" to "stalled" after 30 s (`task_node.go:56-60`). `Blocked` returns
  `isJob` for "stalled", so false for a service. The same conflation at `run.go:294-297` marks it complete, so
  "all requested tasks are running" is printed too early.

### S8. `unstall` never restores "starting"
- **Input:** a service in "starting" is silent for 30 s, then prints one line, still before readiness.
- **Expected:** phase "starting". **Observed:** phase "running", which unblocks dependants.
- **Evidence:** the message is `"starting with no output for 30s or more"` (line 59), but line 71 tests
  `HasSuffix(n.Message, "starting")`. The word is a prefix, so the branch is unreachable. Distinct from S7: fixing
  either one leaves the other.

### S9. Service with policy Never or OnFailure is killed when ready
- **Input:** run only `web`: `sh: ./server`, `ports: 8080`, `restartPolicy: Never`.
- **Expected:** the policy governs what happens after exit; the server keeps running.
- **Observed:** once ready, kit prints "exiting because all requested tasks completed" and stops it.
- **Evidence:** 297 treats a running service as complete, 302-303 remove it from `pendingTasks` because the policy is
  not Always, and 308-312 call `cancel()`. The comment at 295 defines this "complete" as "ready to serve", not finished.
  (If "exit when ready" is intended for such services, this is a documentation gap instead.)

### S10. `restart()` runs before `queueChildren()`
- **Input:** job `gen` with `restartPolicy: Always`; `use` depends on it.
- **Expected:** `use` is queued as soon as `gen` succeeds.
- **Observed:** `use` is always queued at least 3 s late. It can also be dropped (*race*): the restart event is already
  queued ahead of the child event, so if the new `gen` run sets "waiting" before the child event is handled, `use` is
  blocked and the event is discarded (345-353). This can repeat on every cycle.
- **Evidence:** 553-556; `restart` sleeps 3 s and sends the event itself (489-497). It also keeps a held `mutex` for those 3 s.

### S11. Phase published before gen: a diamond child can run twice (*race*)
- **Schedule:** `c` depends on jobs `a` and `b`.
  1. `a` succeeds: gen(a)=1, child event E1 is queued.
  2. `b` sets "succeeded" (552) but has not yet reached `nextGen` (416).
  3. The main loop handles E1: neither parent blocks; it records {a:1, b:0} and starts `c`.
  4. `b` sets gen(b)=1 and queues E2. `fresh` sees 1 > 0, so the running `c` is cancelled and started again.
- **Expected:** one run, which is the stated purpose of `dispatches` (`dispatch.go:12-15`).
- **Evidence:** `setStatus` and `nextGen` take the lock separately. Between them come terminal output, logging and up
  to two channel sends. The same gap exists at 467/468 and 428/429.

### S12. A run waiting for the node lock cannot be cancelled
- **Schedule:** watched job `j` takes 60 s to run and 3 s to stop. Edit 1 cancels run 1; run 2 waits at 377. Edit 2
  arrives while run 1 is stopping.
- **Expected:** one further run.
- **Observed:** run 2 and run 3 both run in full, one after the other.
- **Evidence:** a run registers its cancel function only after it gets the lock (377-381), so edit 2's `doCancel` calls
  run 1's function again. Run 2 is never told it was superseded. For a service, run 3 stays queued behind run 2 and
  starts when run 2 exits, even with `restartPolicy: Never`.

### S13. Documented lowercase task types are mishandled
- **Input:** `type: service` with `sh: ./worker`; `b` depends on it. The field comment documents `"service" or "job"`.
- **Expected:** a service, or a validation error.
- **Observed:** `b` is not queued while the worker runs, and the default restart policy becomes Never.
- **Evidence:** constants are `"Service"`/`"Job"` (`task_type.go:6-7`). `GetType` returns the raw string and `Validate`
  does not check it. `run.go:477` then takes the job path, while `blocked()` (`task_node.go:128`) compares with `"Job"`
  and so treats the same task as a non-job.

### S14. Source changes inside a watched directory are skipped
- **Input:** `watch: src`, `targets: bin/app`; the target is newer than the `src` directory. Edit the existing file `src/main.go` in place.
- **Expected:** a rebuild. **Observed:** the watcher logs "changed, re-running", then the task is "skipped".
- **Evidence:** `run.go:124-139` watches directories recursively, but `Skip` only calls `os.Stat` on each watch entry. An
  in-place write does not change the directory's mtime, so the target still looks newer (199) and `run.go:427` skips.

### S15. Watch on a single file is lost after an atomic save
- **Input:** `watch: main.go`; save with a tool that writes a temporary file and renames it over the original (`sed -i`).
- **Expected:** a re-run, and later edits still watched. **Observed:** neither.
- **Evidence:** 142 adds the file itself, so the watch is on the old inode. Replacement gives attribute/delete-self events,
  which fsnotify maps to Chmod/Remove; 156-175 handle only Write and Create and never re-add the path. Watched directories
  are not affected, because a rename into them is reported as Create.

### S16. Watcher errors are never read
- **Schedule:** a burst of file changes overflows the inotify queue.
- **Expected:** the error is logged and watching continues. **Observed:** that task gets no more watch events.
- **Evidence:** the select at 153-176 never receives from `watcher.Errors`. In the pinned fsnotify version, `sendError`
  blocks in the event-reading goroutine until the error is read or the watcher is closed (`backend_inotify.go:177-184,435`).

### S17. HTTP probe can hang for ever
- **Input:** `livenessProbe: http://localhost:8080/`; the server accepts connections but, when deadlocked, never replies.
- **Expected:** the probe counts a failure. **Observed:** no failure is ever counted, and the loop does not see cancellation.
- **Evidence:** `http.Get` uses the default client, which has no timeout, and `ctx` is not passed.

### S18. Host process is killed without its grace period
- **Input:** a host service that cleans up on SIGTERM, `terminationGracePeriodSeconds: 30`; stop or re-run it.
- **Expected:** SIGTERM, up to 30 s, then SIGKILL. **Observed:** the main process is sent SIGKILL at once.
- **Evidence:** `exec.CommandContext` calls `Process.Kill` on cancellation (checked in the Go source); `cmd.Cancel` is not
  overridden. The SIGTERM goroutine at 56-61 waits for the same context, so the two merely race.

### S19. Old stop goroutine can stop the restarted container (*race*)
- **Schedule:** a container service exits; after 3 s `restart` calls `cancel()` and queues a new run. The old goroutine (190-195)
  wakes and starts `stop`; the new run starts the same named container before `stop` reaches `ContainerStop`.
- **Expected:** only the old instance is affected. **Observed:** the new instance is stopped.
- **Evidence:** `stop` looks the container up by name (266), `Run` does not wait for the goroutine, and an unchanged
  container is reused with the same ID. The window is narrow: `stop` normally gets there first.

## Confirmed findings: port parsing and use

### P1. Integer ports wrap silently
- **Input:** `ports: 70000`, or `ports: -1`.
- **Expected:** a range error, as for the string `"70000"` (`port.go:44`).
- **Observed:** ports 4464 and 65535.
- **Evidence:** decoded into `int`, then converted with `uint16(i)` and no check (`ports.go:31-33`).

### P2. `ports: null` becomes port 0
- **Input:** YAML with an empty `ports:` key, i.e. JSON `{"ports": null}`.
- **Expected:** no ports; `encoding/json` convention is that null is a no-op.
- **Observed:** `Ports{{ContainerPort: 0}}`. A job becomes a service with a probe on `localhost:0`, so its children wait for ever.
- **Evidence:** `encoding/json` calls `UnmarshalJSON` with `null` for a non-pointer field (checked in `indirect`). At line 32
  decoding null into an `int` succeeds and leaves 0, so line 33 appends it. A literal `ports: 0` is accepted too.

### P3. Default readiness probe uses the container port
- **Input:** `image: nginx`, `ports: "80:8080"` (this project's order is container:host).
- **Expected:** probe `localhost:8080`, where the port is published.
- **Observed:** probe `localhost:80`. The service never becomes ready and is cancelled after 20 failures (then S4 applies);
  if something else listens on 80, it is reported ready wrongly.
- **Evidence:** `task.go:111` uses `Ports[0].ContainerPort`; `probe.go:27` dials localhost; `container.go:232-235` and
  `kubernetes.go:337,375` publish on the host port. Host processes have no mapping, so they are not the case described here.

### P4. Printed URL has port 0
- **Input:** `ports: 8080`, or `ports: [{containerPort: 8080}]`.
- **Expected:** `http://localhost:8080`. **Observed:** `http://localhost:0`.
- **Evidence:** both forms leave `HostPort` at 0, and `run.go:321` reads the field instead of `GetHostPort()`. `Ports.Less`
  (`ports.go:13`) has the same mistake and sorts defaulted ports first.

### P5. Two host ports for one container port: only the last is kept
- **Input:** `ports: "80:8080 80:8081"`.
- **Expected:** both published, or an error. **Observed:** only 8081.
- **Evidence:** `container.go:233` assigns a new one-element slice instead of appending, although the type allows several
  bindings. `Ports.Map` (`ports.go:62`), used for Kubernetes forwarding, overwrites in the same way.

### P6. Invalid probe ports are silently replaced
- **Input:** `readinessProbe: http://localhost:70000/`, `tcp://localhost:70000`, or `tcp://localhost` (no port).
- **Expected:** a parse error.
- **Observed:** the first two probe port 65535; the last probes port 0.
- **Evidence:** `url.Parse` checks only that the port is digits. `parsePort` discards the `ParseUint` error; on a range error
  `ParseUint` returns the largest 16-bit value (65535), and on an empty string it returns 0.
  `HTTPGetAction.Unstring` has the same pattern.

### P7. Integers are rejected inside a port list
- **Input:** `ports: [8080]`.
- **Expected:** the same as `ports: 8080` or `ports: ["8080"]`. **Observed:** a JSON type error.
- **Evidence:** list elements go to `Port.UnmarshalJSON`, which accepts only an object or a string (`port.go:19-34`).

## Hypotheses (not confirmed)

- **H1.** Probe goroutines are not waited for. A probe already in flight when its run is cancelled can still call its callback
  and overwrite the phase of the next run ("failed" or "running"). The path exists; how likely it is was not assessed.
- **H2.** `StartServer` calls `wg.Add(1)` from its own goroutine (`server.go:160`), which can race with `wg.Wait()` at
  `run.go:238` if the context is cancelled immediately after start.
- **H3.** `host.Run` returns when the main process and its output pipes are finished. A descendant that redirected its output may
  outlive it for the grace period, overlap the next run, or be orphaned if kit exits before the delayed SIGKILL.
- **H4.** After a normal exit, the same goroutine sends SIGKILL to the old process group ID after the grace period. If that ID
  has been reused, an unrelated group would be hit.
- **H5.** `semaphores: {s: 0}` is accepted, and every user of `s` then waits for ever. This may be intended as "disabled".
- **H6.** `net.Dial` in `probe.go:27` never closes its connection. Go's finalizer should reclaim it eventually, but
  descriptors may build up between garbage collections.

## Limits

- Nothing was executed, so no finding has a runtime reproduction.
- Kubernetes, server and UI code was read only where it affects scheduling or ports, and was not audited in full.
- The first listing of `types/` was too long and the tool saved it outside this directory. That file was not opened; the
  sources were printed again in smaller parts.

## Commands run

All commands were run through a shell; `R` is `go env GOROOT` and `M` is `go env GOMODCACHE`.

1. `cd /home/user/w-802b7551 && cat TASK.md && ls -laR . | head -80`
2. `cd internal && cat -n run.go; cat -n dag.go; cat -n task_node.go`
3. `cd internal && for f in types/port.go types/ports.go types/task.go types/tasks.go types/strings.go types/probe.go types/tcp*.go types/http*.go types/spec.go types/work*.go types/env*.go util/*.go probe.go dispatch.go; do echo "== $f"; cat -n $f; done`
4. `cd internal && ls -la verified/*; for f in $(find verified -type f) proc/proc.go proc/host.go proc/noop.go proc/container.go server.go terminal.go log_writer.go func_writer.go; do echo "== $f"; cat -n $f; done`
5. `cd internal && cat -n proc/kubernetes.go; cat ../go.mod | head -30`
6. `cd internal && tail -n +60 types/port.go; for f in types/ports.go types/task.go types/tasks.go types/strings.go; do echo "== $f"; cat -n $f; done`
7. `cd internal && for f in types/probe.go types/tcp*.go types/http*.go util/*.go probe.go dispatch.go color.go; do echo "== $f"; cat -n $f; done`
8. `cd internal && for f in types/spec.go types/work*.go types/env*.go types/volume*.go types/named_task.go types/task_type.go types/host_path.go types/metadata.go; do echo "== $f"; cat -n $f; done; grep -n 'containerPort\|hostPort\|ports\|phase' index.html | cut -c1-160 | head -40`
9. `R=$(go env GOROOT); M=$(go env GOMODCACHE); go version; grep -n 'func indirect' -A62 $R/src/encoding/json/decode.go; grep -n 'func CommandContext' -B14 -A14 $R/src/os/exec/exec.go; grep -n 'func validOptionalPort' -A18 $R/src/net/url/url.go; ls -d $M/github.com/fsnotify/* $M/golang.org/x/sync* $M/sigs.k8s.io/yaml*`
10. `F=$M/github.com/fsnotify/fsnotify@v1.6.1-0.20221221211819-c6f5cfa163ed/backend_inotify.go; grep -n 'sendError' -A10 $F | head -90; grep -n 'IN_DELETE_SELF\|IN_MOVE_SELF\|IN_MOVED_TO\|IN_ATTRIB' $F; sed -n '/^func (s \*Weighted) Acquire/,/^}/p' $M/golang.org/x/sync@v0.22.0/semaphore/semaphore.go`
11. `cat > REPORT.md <<'EOF' ...` (wrote this report)
12. `cat > <session scratchpad>/fix.py <<'EOF' ...; python3 <session scratchpad>/fix.py; ls -la . ; grep -n '^### P6' -A8 REPORT.md; tail -3 REPORT.md | cut -c1-120` (corrected P6 and added this list; the
    helper script, which edits only this report, was written to the session scratchpad outside this directory)
