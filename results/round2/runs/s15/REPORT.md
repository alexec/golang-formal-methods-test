# Audit: scheduler and port parsing

Method: manual code review only. Nothing was built, run or tested, and no production file was changed. "Confirmed"
means that the behaviour follows from the source by a complete trace; it does not mean that it was
reproduced at run time. Paths are relative to `internal/`. Severity is my judgement.

## Summary

| # | Sev. | Location | Defect |
|---|---|---|---|
| 1 | High | dag.go:68-74 | Cycles with no root above them are not detected; the run hangs |
| 2 | High | run.go:535-542, 499-503 | Semaphore permit leaks on cancel and on log-file failure |
| 3 | High | run.go:457-473, 535-538 | Probe failure ends as "cancelled"; the task is never restarted |
| 4 | High | task_node.go:71 | `unstall` turns a starting service into "running" |
| 5 | High | task_node.go:56-60, phase.go:10, run.go:294 | A service that stalls while starting counts as up |
| 6 | High | types/task.go:111 | Default readiness probe uses the container port, not the host port |
| 7 | Med | run.go:552-556 | `Always` jobs queue children only after the restart delay, and race the restart |
| 8 | Med | run.go:428, 467, 481, 552 with 416 | Phase is published before the gen is bumped; a child can run twice |
| 9 | Med | run.go:481, 467, 552-556 | A service that exits 0 releases its children a second time |
| 10 | Med | probe.go:45-54, run.go:466-468 | One failed readiness check restarts all dependents |
| 11 | Med | run.go:368, 377-381 | A superseded run waiting for the task lock cannot be cancelled |
| 12 | Med | run.go:446-448 | Cancelled semaphore wait is reported as "failed" |
| 13 | Med | run.go:437-438, 477-482 | No cancel check after the mutex wait; a cancelled service releases children |
| 14 | Med | run.go:499-503 | Log-file failure bypasses the restart policy |
| 15 | Med | probe.go:22-57 | A probe in flight can overwrite the status of a finished or newer run |
| 16 | Med | probe.go:30 | HTTP probe has no timeout; a hung server is never detected |
| 17 | Med | types/task.go:177-185 | `Skip` checks only a watched directory's own mtime |
| 18 | Med | run.go:156-175 | Replacing a watched file (atomic save) is missed and ends the watch |
| 19 | Med | types/ports.go:31-33 | Integer ports are truncated to 16 bits |
| 20 | Med | types/ports.go:31-33 | `ports: null` creates port 0 and makes the task a service |
| 21 | Low | types/probe.go:91-94, http_get_action.go:30 | Invalid probe ports are silently replaced |
| 22 | Low | run.go:321 | Prints `http://localhost:0` when the host port is defaulted |
| 23 | Low | types/ports.go:59-65, proc/container.go:233 | Second mapping of one container port is dropped |
| 24 | Low | probe.go:27 | TCP probe never closes its connection |
| 25 | Med | proc/host.go:35 (adjacent) | Process is SIGKILLed at once; the grace period has no effect on it |

## Confirmed findings

### 1. Rootless dependency cycles are accepted: dag.go:68-74
- Input: `a` depends on `b`, `b` depends on `a`; or `a` depends on `a`. Run `a`.
- Expected: `dependency cycle detected: ...` (run.go:62-64).
- Observed: the search starts only at nodes with no parents. Neither node qualifies, so `findCycle` returns
  nil. run.go:92-96 then queues nothing, and the main loop waits until the user interrupts it.
- Evidence: the condition `len(d.Parents[name]) == 0`. A cycle is found only if it is downstream of a root.
  An unrelated root elsewhere in the graph does not help.

### 2. Semaphore permits leak: run.go:535-542 and 499-503
- Input: `semaphores: {s: 1}` and a watched task `t` with `semaphore: s`. Edit a watched file while `t` runs.
- Expected: the cancelled run returns its permit and the new run starts.
- Observed: the old run returns at line 537, before `Release` at 541. The new run blocks at line 446 for ever,
  as does any other user of `s`. The return at 502 leaks in the same way when the log file cannot be created.
- Evidence: line 541 is the only `Release` and it is not deferred (the mutex at 439 is). With N permits, N cancels exhaust it.

### 3. A failed probe never restarts the task: run.go:457-473, 535-538
- Input: a service with a `livenessProbe`, default policy (`Always`), whose endpoint starts to fail. Also a service
  whose default readiness probe fails 20 times (about 100 s).
- Expected: restart. task.go:47 says of the liveness probe "it will be restarted if not".
- Observed: the callback sets "failed" and calls `cancel()`. `p.Run` returns, `ctx.Err()` is `Canceled`, so line 536
  overwrites the phase with "cancelled" and returns before the restart at 546-548. Nothing queues the task again.
- Consequence: with policy `Never`, exit depends on the main loop reading "failed" before it becomes
  "cancelled". If it loses that race the workflow stays up with the task dead.

### 4. `unstall` restores the wrong phase: task_node.go:71
- Input: service `S` with a port prints nothing for 30 s while starting, then prints one line before the port opens.
- Expected: the phase returns to "starting", as the comment at line 64 says.
- Observed: the phase becomes "running". `S` no longer blocks dependents and counts as complete.
- Evidence: line 59 builds `"starting with no output for 30s or more"`. The word is a prefix, but line 71 tests
  `HasSuffix(..., "starting")`, which is never true for that message.

### 5. A service stalled while starting is treated as ready: task_node.go:56-60, verified/phase/phase.go:10-11, run.go:294-297
- Schedule: `C` depends on `S` (service, port never opens, silent) and job `J`. At 30 s `S` goes
  "starting" -> "stalled". `J` succeeds at 40 s and queues `C`.
- Expected: `C` waits, since `S` was never ready.
- Observed: `Blocked("stalled", false)` is false, so `C` starts. The completion check likewise reports "all requested
  tasks are running", or exits as completed if the policy of `S` is not `Always`.
- Evidence: "stalled" is entered from both "starting" and "running", and neither consumer tells them apart.
  This is separate from #4: it needs no output, and fixing #4 does not fix it.

### 6. Default readiness probe uses the container port: types/task.go:111
- Input: `image: nginx`, `ports: "80:8080"` (the format is container:host, port.go:42-67).
- Expected: probe `localhost:8080`, the published port.
- Observed: `probeLoop` dials `localhost:80` (probe.go:27). The healthy service fails its probe and is cancelled (#3),
  or is judged ready because something else listens on 80.
- Evidence: container.go:232-235 publishes `GetHostPort()`, and the Kubernetes forwarder also listens on the host
  port (kubernetes.go:375). Both make the container port the wrong one to dial.

### 7. `Always` jobs delay and may lose child dispatch: run.go:552-556
- Input: job `P` with `restartPolicy: Always`, and `C` depending on `P`.
- Expected: `C` is queued when `P` succeeds.
- Observed: `restart()` waits 3 s and sends `P`'s own restart event first; `queueChildren()` comes after it. `C` is always
  at least 3 s late.
- Losing schedule: main loop receives `P` and starts run 2, which waits for the lock; run 1 queues `C` and
  unlocks; run 2 sets "waiting"; main loop receives `C`, finds `P` blocking, and drops the event (351-353).
  This can recur every cycle.

### 8. Child can run twice because phase precedes gen: run.go:416, 428-429, 467-468, 481-482, 552-556
- Schedule: `C` depends on `A` and `B`. `A` succeeds and queues `C`. `B` sets "succeeded" (gen still 0). Main loop takes
  `A`'s event for `C`: no parent blocks, so it records `{A:1, B:0}` and starts `C`. `B` then bumps its gen to 1 and
  queues `C`; `fresh` returns true, and the running `C` is cancelled and started again.
- Expected: one run. dispatch.go:12-15 says this check exists to prevent the double run.
- Evidence: `setNodeStatus` publishes the phase, then logs and sends on `events` (may block) before `nextGen`.
  With `B` an `Always` job, #7 widens the window to 3 s, so it is easy to hit.

### 9. A service that exits 0 releases children again: run.go:481-482 / 467-468, then 556
- Input: `S: {type: Service, restartPolicy: Never, sh: "sleep 2"}`, and `C` depending on `S`.
- Expected: one release of `C` per run of `S`.
- Observed: `C` is queued at "running" (gen 1) and again when `S` exits (gen 2). `fresh` accepts the second event, so a
  running `C` is cancelled and restarted, or a finished `C` runs again.
- Evidence: line 556 is not limited to jobs, or to runs that have not yet released their children.

### 10. A readiness blip restarts dependents: probe.go:45-54, run.go:466-468
- Schedule: `S` is ready (success count 1, children queued). One later check fails, which resets successes to 0 but is
  far below the failure threshold of 20. The next check succeeds.
- Expected: no change, because the probe never reached "failed" (see the comments at types/probe.go:21-24).
- Observed: `successes == 1` again, so the callback fires, the gen is bumped, and every child is cancelled and rerun.

### 11. Superseded waiting runs are not cancelled: run.go:368, 377-381
- Schedule: job `J` (watched) is running and takes 1 s to stop. Two file changes arrive 300 ms apart. Event 1 cancels
  run 1, and run 2 waits at 377. Event 2 calls `doCancel`, which still holds run 1's function; run 3 also waits.
- Expected: only the newest run executes.
- Observed: runs 2 and 3 each execute in full. For a service, the first to get the lock runs indefinitely and the
  other goroutine stays parked behind it.
- Evidence: `setCancel` is called only after `node.mu.Lock()` succeeds.

### 12. Cancelled semaphore wait becomes "failed": run.go:446-448
- Input: two jobs share a one-permit semaphore. Interrupt the workflow while one is waiting.
- Expected: "cancelled", as at line 536, and a clean return.
- Observed: `Acquire` returns `context.Canceled`, the phase is set to "failed", and lines 249-264 return `failed tasks: [...]`.
- Related: if a watch event supersedes a waiting `Never` job, the main loop can read that "failed" and
  shut down the whole workflow (283-285).

### 13. Cancelled run proceeds after the mutex wait: run.go:437-438, 477-482
- Schedule: service `S` (no ports, `mutex: m`, watched) waits for `m`, held by job `X`. A watched file changes, so the
  waiting run is cancelled. `X` finishes.
- Expected: the cancelled run stops when it gets the mutex.
- Observed: it sets "running" and queues children before `p.Run` notices the cancelled context. `C` can start with no `S`
  process, and is then restarted when the replacement run of `S` releases it.
- Evidence: line 389 checks the context before the mutex wait; nothing checks it afterwards.

### 14. Log-file failure bypasses the restart policy: run.go:499-503
- Input: a service named `build/api`. Its log path is `logs/build/api.log`, but only `logs` is created (line 106).
- Expected: the policy is applied as at 544-548, or the workflow exits with an error.
- Observed: the phase is "failed" and the run returns. With `Always` or `OnFailure` there is no restart, and the exit
  check requires `Never`, so the workflow idles. A service without ports has already released its children at 482.

### 15. Stale probe callback overwrites status: probe.go:22-57, run.go:456-474
- Schedule: a readiness check for run 1 succeeds; before its callback runs, run 1 is cancelled and sets "cancelled", and
  run 2 sets "starting". The callback then sets "running" and queues children.
- Expected: a cancelled run cannot change the node.
- Observed: run 2 is shown as ready before it is, and dependents start. The probe goroutine is not joined, and neither
  `probeLoop` nor the callback checks the context after the network call.
- Variant: after a crash the context stays live for the 3 s restart wait, so probes continue against a dead process.

### 16. HTTP probe has no timeout: probe.go:30
- Input: a liveness endpoint that accepts connections but never answers.
- Expected: failures accumulate to the threshold.
- Observed: `http.Get` uses the default client, whose zero `Timeout` means none, and no context is passed. The first check
  blocks for as long as the connection lasts; the failure count never rises.

### 17. `Skip` misses edits inside watched directories: types/task.go:177-185
- Input: `watch: src`, `targets: bin/app`, with `bin/app` built. Edit `src/main.go` in place.
- Expected: a rebuild; run.go:124-139 watches directories recursively for this purpose.
- Observed: an in-place write does not change the mtime of `src`, the only time `Skip` reads. The watcher queues the
  task, then line 427 marks it "skipped" and releases children against a stale target.

### 18. Atomic saves of a watched file are lost: run.go:156-175
- Input: `watch: config.yaml`. An editor writes a temporary file and renames it over `config.yaml`.
- Expected: a re-run, now and on later edits.
- Observed: the watch is on the old inode. Only attribute and delete events arrive, and the loop ignores every Op except
  Write and Create. The library drops the watch on delete-self, and nothing adds it again, so later edits are missed too.
- Evidence: fsnotify `backend_inotify.go`:273-274 and 448-458. Watched directories are not affected, because the
  rename appears there as a Create.

### 19. Integer ports are truncated: types/ports.go:31-33
- Input: `65616`, `70000`, `-1`.
- Expected: a range error. The string form `"70000"` gets one from `ParseUint(..., 10, 16)` (port.go:44).
- Observed: `uint16(i)` gives 80, 4464 and 65535, with no error.

### 20. `ports: null` becomes port 0: types/ports.go:31-33
- Input: JSON `{"ports": null}`.
- Expected: no ports; `encoding/json` documents that null should by convention be a no-op.
- Observed: the decoder calls `UnmarshalJSON` with `null`. Unmarshalling null into an `int` succeeds and leaves 0, so
  `Port{0}` is appended. `GetType` then returns `Service`, the policy becomes `Always`, and readiness dials port 0, which fails.
- Note: an empty `ports:` key in YAML should reach this path through YAML-to-JSON conversion, but the loader is
  not in this snapshot, so that step is inferred.

### 21. Invalid probe ports are swallowed: types/probe.go:91-94, types/http_get_action.go:30
- Input: `readinessProbe: http://localhost:70000/health`.
- Expected: a parse error.
- Observed: the error is discarded and the port is set to 0; `GetPort` then selects 80, so a different server is
  probed. `tcp://localhost:70000` dials port 0 and always fails.

### 22. Wrong URL in the "running" message: run.go:321
- Input: `ports: 8080` (integer), or `{"containerPort": 8080}`.
- Expected: `http://localhost:8080`.
- Observed: `http://localhost:0`. Both forms leave `HostPort` at 0, and this line reads the field, not `GetHostPort()`.
  `Ports.Less` (ports.go:13) has the same mistake and sorts such ports as 0.

### 23. Duplicate container ports collapse: types/ports.go:59-65, proc/container.go:233
- Input: `ports: "80:8080 80:8081"`.
- Expected: both host ports are published, or the input is rejected.
- Observed: only 8081. Each site assigns by container port and overwrites the first entry; Docker's binding type is a
  list and could hold both.

### 24. TCP probe connections are not closed: probe.go:27
- Input: any service with a port; the default probe keeps running every 5 s after readiness.
- Expected: each connection is closed after the check.
- Observed: the connection is discarded unclosed. It lasts until garbage collection finalises it, so descriptors accumulate
  between collections and the service sees idle clients.

### 25. Adjacent: the grace period does not protect the process: proc/host.go:35
- Input: a host task that traps SIGTERM to clean up. Cancel it by a file change or shutdown.
- Expected: SIGTERM, then SIGKILL after `terminationGracePeriodSeconds`.
- Observed: `exec.CommandContext` calls `Process.Kill` as soon as the context ends, while `stop` sends SIGTERM from another
  goroutine. The main process therefore has essentially no time to clean up.
- Evidence: `cmd.Cancel` is not overridden; its default in `os/exec/exec.go`:501-503 is `Process.Kill`.

## Hypotheses (not confirmed)

- **Lower-case types.** task.go:37 documents `"service"` or `"job"`, but the constants are `Service` and `Job` and nothing
  validates the value. `type: service` runs through the job branch and never counts as complete. Whether a
  schema rejects it earlier is not visible here. `restartPolicy` is also unvalidated: `never` acts like `OnFailure`.
- **`ports: [8080]` is rejected**, though `8080`, `"8080"` and `["8080"]` are accepted (port.go:31-34). The behaviour is
  certain; whether it is intended is not.
- **Port 0** is accepted from `"0"` and `{}`. It may deserve a validation error.
- **Watcher errors.** `watcher.Errors` is never read, and the library's `sendError` blocks until it is. One event overflow
  would stop that task's watching for good. How likely an overflow is was not assessed.
- **False stall.** `setNodeStatus` sets the phase before it resets the stall timer (405-406). An old timer that expires
  between the two marks a new run stalled.
- **Server WaitGroup race.** `StartServer` calls `wg.Add(1)` in its own goroutine (server.go:160), which can race with `wg.Wait()` on
  an early shutdown.
- **Sub-second probe settings.** `period=500ms` becomes 0 and then the 5 s default (types/probe.go:84-87). This may be an accepted limit.

## Limits

- No race detector, test or model was used. The schedules in #7, #8, #11, #12 (related case), #13 and #15 come from reading.
- `main`, the YAML loader, the schema, the README and `tla/README.md` (cited in dispatch.go:15) are not in the
  snapshot, so intent is taken from code comments.
- The UI server, Docker and Kubernetes code were read only where they touch scheduling or ports.
- Library behaviour was checked in the module cache and the installed Go 1.27.5 sources; `go.mod` names 1.26.0.

## Commands run

All were read-only except the one that wrote this file. `$D` is this directory. The tool saved one oversized
output (command 5) to its own results folder outside `$D`; I did not open that copy.

1. `cd $D; cat TASK.md; ls -laR . | head -100`
2. `cd $D/internal; date; cat -n run.go`
3. `for f in dag.go dispatch.go task_node.go probe.go log_writer.go func_writer.go terminal.go server.go util/*.go verified/*/*.go types/port.go types/ports.go; do echo "== $f"; cat -n $f; done`
4. The same loop over `types/task.go types/tasks.go types/spec.go types/workflow*.go types/strings.go types/probe.go types/env*.go types/http* types/tcp* types/named* types/task_type.go types/metadata.go`, then `head -5 ../go.mod`
5. The same loop over `proc/*.go`
6. `cd $D/internal/proc; cat -n host.go proc.go noop.go; sed -n '43,350p' container.go | cat -n | sed -n '18,330p'`
7. `sed -n '40,220p' kubernetes.go`
8. `sed -n '220,460p' kubernetes.go; grep -n "ort" kubernetes.go container.go | grep -v import; grep -n "phase\|message" ../index.html | head -40`
9. `cd $D; grep -n "fsnotify\|x/sync" go.mod; go env GOROOT; go env GOMODCACHE; go version`; `ls -d` of the fsnotify and x/sync module directories; `grep -n` for inotify flags and `sendError` in fsnotify; `grep -n -A8 "cmd.Cancel = func"` in `os/exec/exec.go`; `grep -n -B2 -A45 "^func indirect"` in `encoding/json/decode.go`
10. `go env GOMODCACHE; awk` for the x/sync version in go.mod; `grep -n -A60 ") Acquire("` in `semaphore.go`; `go env GOROOT; grep -n "MaxBytes\|Timeout" net/http/client.go | head`
11. `cat > REPORT.md` (this file), then `sed -i` to tidy one phrase, `ls -la` and `date`
