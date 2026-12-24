# Audit: scheduler and port parsing

Method: manual code review only. Nothing was compiled or run, no tests were added, and no production file was changed.
"Confirmed" means the failure follows directly from the quoted code path. It does not mean that it was reproduced.

## Summary

| # | Requirement | Location | Defect |
|---|---|---|---|
| 1 | Consecutive failed checks | `internal/probe.go:45-50` | Failure count is never reset by a success |
| 2 | Dependencies complete or ready | `internal/run.go:349-355` | Only the last parent checked decides `blocked` |
| 3 | Dependencies complete or ready | `internal/run.go:488-494` | A readiness probe is ignored when the service has no `ports` |
| 4 | Dependencies complete or ready | `internal/verified/phase/phase.go:10-11`, `internal/task_node.go:53-63` | A service that stalls while starting counts as ready |
| 5 | Restart on failure | `internal/run.go:560` | `restartPolicy: OnFailure` is never acted on |
| 6 | Restart on failure | `internal/run.go:467-485, 546-549` | A task failed by a probe is not restarted |
| 7 | Restart on failure | `internal/run.go:510-514` | A log-file failure returns before the restart logic |
| 8 | Port round trip | `internal/types/port.go:42-67` | Written as `host:container`, read as `container:host` |
| 9 | Up-to-date skip | `internal/types/task.go:189-201` | Uses the newest target, not the oldest |
| 10 | Up-to-date skip | `internal/types/task.go:179-187` | For a directory source, only the directory's own mtime is checked |

Findings 11-15 are confirmed from the code but fall outside the five listed requirements.

## Confirmed findings: listed requirements

### 1. Non-consecutive probe failures accumulate
- **Location:** `internal/probe.go:45-50` (compared at line 54)
- **Expected:** failure is declared after `failureThreshold` failed checks in a row.
- **Observed:** it is declared after that many failures in total since the loop started.
- **Input:** a liveness probe with `failureThreshold: 3, successThreshold: 1`, and results `F S F S F`. At the fifth check `successes=0, failures=3`, so `callback(false, err)` runs although there were never two failures in a row.
- **Evidence:** the failure branch sets `successes = 0`, but the success branch only does `successes++`. `failures` is assigned nowhere else. `types/probe.go:23` documents "Minimum consecutive failures".

### 2. A later unblocked parent hides an earlier blocked one
- **Location:** `internal/run.go:349-355` (assignment at 351)
- **Expected:** a task is blocked if any parent is blocked.
- **Observed:** `blocked = parent.blocked()` overwrites the previous value on each iteration, so only the last parent counts.
- **Schedule:** `C.dependencies: [A, B]`, all jobs. A runs for 60 s and B for 1 s. B succeeds and queues C. The loop sets `blocked=true` for A, then `blocked=false` for B, and C starts while A is running. It also starts if A has failed under a policy that does not end the workflow.
- **Evidence:** there is no `break` and no `||`. `DAG.AddEdge` keeps dependency order, so this example is deterministic. The code logs "blocked by A" and then starts C anyway.

### 3. A readiness probe without `ports` does not gate dependents
- **Location:** `internal/run.go:488-494`
- **Expected:** dependents wait until the configured readiness probe succeeds.
- **Observed:** if `t.Ports == nil`, the service becomes `running` and `queueChildren()` is called at once, before its process starts.
- **Input:** `A: {sh: "sleep 20; ./server", readinessProbe: "http://localhost:8080/ok"}` and `B: {dependencies: [A]}`. B starts immediately.
- **Evidence:** `Task.GetType` (`task.go:208`) makes A a Service because of the probe alone. The branch tests `t.Ports`, not `t.GetReadinessProbe()`, and `phase.Blocked("running", false)` is false. When the probe later succeeds, `queueChildren()` runs again and B is cancelled and started a second time.

### 4. A service that stalls while still starting counts as ready
- **Location:** `internal/verified/phase/phase.go:10-11`, with `internal/task_node.go:53-63`
- **Expected:** a service that has not passed readiness still blocks its dependents.
- **Observed:** `markStalled` turns `starting` into `stalled`, and `Blocked("stalled", isJob=false)` returns false.
- **Schedule:** service A has `ports: [8080]`, prints nothing, and needs 60 s to listen. Job B takes 40 s. `C.dependencies: [A, B]`. At about 30 s (the default timeout) A goes from `starting` to `stalled`. At 40 s B succeeds and queues C. A is not blocked, so C starts about 20 s before A is ready. A file change on a watched C has the same effect.
- **Evidence:** the original phase is kept only in the message suffix, which `unstall` reads but `blocked()` does not. The main loop (`run.go:299-302`) also counts such a service as complete, so it can report "all requested tasks are running" too early. This is independent of finding 2.

### 5. `restartPolicy: OnFailure` never restarts
- **Location:** `internal/run.go:560-565`
- **Expected:** a failed task with `OnFailure` is started again.
- **Observed:** only `"Always"` calls `restart()`. An `OnFailure` task sets `failed` and returns.
- **Input:** `A: {sh: "exit 1", restartPolicy: OnFailure}`. A runs once.
- **Evidence:** `task.go:85` documents `Always, Never, OnFailure`, but no code under `internal/` handles `OnFailure`. The main loop exits only for a failed task whose policy is `Never` (`run.go:288`), and A stays in `pendingTasks`. Kit therefore neither retries nor exits, and waits until it is interrupted.

### 6. A task failed by a probe is not restarted, even with `Always`
- **Location:** `internal/run.go:467-472, 480-483` (cancel) and `546-549` (early return)
- **Expected:** a service whose policy is `Always` (the service default) restarts after its liveness or readiness probe declares it failed. `task.go:47` says of the liveness probe: "it will be restarted if not".
- **Observed:** the callback sets `failed` and calls the run's own `cancel()`. When `p.Run` returns, `ctx.Err()` is `context.Canceled`, so the code sets `cancelled` and returns before the hook and restart code.
- **Input:** a service with `livenessProbe: "http://localhost:8080/healthz?failureThreshold=3&period=1s"` that starts answering 500 permanently. After three failures it is stopped and never started again.
- **Evidence:** a probe failure uses the same cancellation as a deliberate stop, and line 546 cannot tell them apart. Two related effects:
  - The `failed` phase is overwritten by `cancelled`, so the shutdown code does not report the failure and `onFailure` does not run.
  - After an ordinary crash, the probe loop keeps running during the 3 s restart delay. If it reaches its threshold then, its `cancel()` makes `restart()` take the `ctx.Done()` branch (line 502), and the restart is lost.

### 7. Failure to create the log file bypasses restart
- **Location:** `internal/run.go:510-514`
- **Expected:** a task with `restartPolicy: Always` is tried again after it enters `failed`.
- **Observed:** the error branch sets `failed` and returns without calling `restart()`.
- **Input:** `A: {sh: "./server", log: "out/a.log", restartPolicy: Always}` where `out/` does not exist yet. A fails once and stays failed, even if `out/` is created a second later.
- **Evidence:** only `logs/` is created (line 109), and the only call to `restart()` is at line 561. Low severity.

### 8. A port mapping swaps its two ports on a round trip
- **Location:** `internal/types/port.go:42-60` (`Unstring`) and `62-67` (`String`)
- **Expected:** `Unstring(p.String())` gives the same container and host ports.
- **Observed:** `String` writes `host:container`, but `Unstring` reads `parts[0]` as the container port and `parts[1]` as the host port.
- **Input:** `Port{ContainerPort: 80, HostPort: 8080}` is written as `"8080:80"` and read back as `Port{ContainerPort: 8080, HostPort: 80}`.
- **Evidence:** lines 44-45 and 54-55 against line 66. `Port.MarshalJSON`/`UnmarshalJSON` and `Ports.MarshalJSON`/`UnmarshalJSON` use these methods, so JSON is affected too. Equal ports are not affected. The code alone does not show which side is wrong. `host:container` is the Docker convention, which suggests `Unstring`; in that case a user's `"8080:80"` is also misread on input.

### 9. A task is skipped when only one output is up to date
- **Location:** `internal/types/task.go:189-201`
- **Expected:** skip only if every target is newer than every source, so the oldest target must be compared.
- **Observed:** the loop keeps the newest target time and compares only that.
- **Input:** `watch: [src]`, `targets: [a, b]`, with mtimes a=10:00, src=11:00, b=12:00. `latestTarget` is 12:00, which is after 11:00, so `Skip()` returns true although `a` is stale.
- **Evidence:** line 196 uses `stat.ModTime().After(latestTarget)`, which computes a maximum. The comment at line 171 says "if they're all newer".

### 10. Changes to files inside a source directory are missed
- **Location:** `internal/types/task.go:179-187`
- **Expected:** files inside a watched directory count as sources.
- **Observed:** `os.Stat` is called on the directory only. Editing an existing file in place does not change its directory's mtime.
- **Input:** `watch: [src/]`, `targets: [bin/app]`. `src/` has mtime 10:00, `bin/app` 11:00, and `src/main.go` is edited in place at 12:00. `Skip()` compares 11:00 with 10:00 and returns true.
- **Evidence:** directories are supported sources, since `run.go:127-139` walks them recursively to add watches. While kit is running, the watcher therefore reports the edit and queues the task, and `Skip()` then skips it.

## Confirmed findings: outside the listed requirements

### 11. One failed readiness check restarts all dependents
- **Location:** `internal/probe.go:45-53`, `internal/run.go:476-479`
- **Expected:** a failure below `failureThreshold` has no effect.
- **Observed:** with the default `successThreshold` of 1, results `S F S` call `callback(true)` twice. The second call runs `queueChildren()`, which increases `gen`. `dispatches.fresh` then returns true, and the main loop cancels and re-runs each dependent whose parents are unblocked.
- **Input:** a ready service that fails one check and passes the next.
- **Evidence:** `successes` returns to 0 on a failure and reaches the threshold again. No state records that the service is already ready.

### 12. A task with two parents can run twice when a parent has an `onSuccess` hook
- **Location:** `internal/run.go:554-566`
- **Expected:** one run for each set of parent completions. Preventing double runs is the stated purpose of `dispatch.go:12-15`.
- **Observed:** a parent becomes `succeeded` (554) before its hook runs (558), but `gen` increases only afterwards, in `queueChildren()` (566).
- **Schedule:** `C.dependencies: [A, B]`. B succeeds at t=0 and its hook takes 10 s. A succeeds at t=5, so C starts with B's gen recorded as 0. At t=10 B's gen becomes 1, C's event is "fresh", and C is cancelled or run again.
- **Evidence:** the order of lines 554, 558 and 566, and the comparison at `dispatch.go:22`. This assumes the workflow is still running at t=10, for example because C is still running.

### 13. Numeric `ports` values are truncated without an error
- **Location:** `internal/types/ports.go:31-35`
- **Expected:** a port above 65535 is rejected, as it is in the string form (`ParseUint(..., 10, 16)`).
- **Observed:** the value is decoded as `int` and converted with `uint16(i)`.
- **Input:** `"ports": 70000` gives container port 4464, and `"ports": -1` gives 65535.
- **Related:** `"ports": null` also decodes into the `int` without error, so it appends `Port{0}` and turns a job into a service.

### 14. The numeric form prints port 0
- **Location:** `internal/run.go:327`, with `internal/types/ports.go:33`
- **Expected:** `http://localhost:8080` for `ports: 8080`.
- **Observed:** `http://localhost:0`. The numeric form leaves `HostPort` at 0, and the log line reads the field instead of calling `GetHostPort()`.

### 15. Two host ports for one container port: the first is dropped
- **Location:** `internal/proc/container.go:233`; same pattern in `internal/types/ports.go:62`
- **Expected:** both host ports are published.
- **Observed:** the map entry is overwritten, so only the last remains.
- **Input:** `ports: [{containerPort: 80, hostPort: 8080}, {containerPort: 80, hostPort: 8081}]` publishes only 8081.

## Hypotheses (not confirmed)

- **Lower-case `type`.** `task.go:37` documents `"service"` or `"job"`, but the constants are `"Service"` and `"Job"`, and `Validate` does not check the value. With `type: job`, `blocked()` gets `isJob=false`, so a running job would not block its dependents. It is a defect only if lower case is meant to be accepted.
- **Stale parent phase during a re-run.** After the main loop dispatches a parent's re-run, the parent stays `succeeded` until its goroutine sets `waiting`. A child event handled in that window would start the child. The window is short, and the child is queued again when the parent finishes.
- **Successful jobs with `restartPolicy: Always`.** `restart()` runs before `queueChildren()` (lines 560-566), so dependents wait an extra 3 s. The new run could also set `waiting` before the main loop handles the child event, which would then be dropped until the next cycle.
- **Hanging HTTP probe.** `http.Get` (`probe.go:30`) has no timeout. A server that accepts a connection and never answers would probably never count as a failed check.
- **Unclosed TCP probe connections.** `probe.go:27` discards the connection without closing it. Go may close it at garbage collection, so the practical effect is uncertain.

## Coverage

Read in full: `run.go`, `probe.go`, `dag.go`, `dispatch.go`, `task_node.go`, `log_writer.go`, `func_writer.go`, `verified/`, `util/`, `proc/`, and in `types/` the port, probe, action, task, tasks, spec, workflow, strings and lifecycle files. `server.go` was read to line 130.
Not reviewed: the rest of `server.go`, `index.html`, `color.go`, `terminal.go`, `go.mod`, `go.sum`, and the env, volume and metadata types (only the start of the env files was seen).

## Commands run

The output of commands 3 and 4 was too long, so the tool harness saved it to its own files outside this directory. Those files were not opened; the relevant sources were read again with commands 5-9.

1. `cd /home/user/w-a6d7aa89 && ls -laR . | head -100 && cat TASK.md`
2. `cd /home/user/w-a6d7aa89/internal && cat -n run.go`
3. `cd /home/user/w-a6d7aa89/internal && for f in probe.go dag.go dispatch.go task_node.go server.go log_writer.go func_writer.go verified/*/*.go util/*.go types/port*.go types/probe.go types/task.go; do echo "== $f"; cat -n $f; done`
4. `cd /home/user/w-a6d7aa89/internal && for f in types/{env*,host_path,http*,life*,metadata,named*,spec,strings,task_type,tasks,tcp*,vol*,work*}.go proc/*.go; do echo "== $f"; cat -n $f; done`
5. `cd /home/user/w-a6d7aa89/internal && cat -n dag.go; cat -n dispatch.go; cat -n task_node.go; cat -n verified/hook/hook.go; cat -n verified/envvar/envvar.go; cat -n verified/phase/phase.go; cat -n util/key_lock.go; cat -n util/key_sema.go`
6. `cd /home/user/w-a6d7aa89/internal && cat -n types/port.go; cat -n types/ports.go; cat -n types/task.go; cat -n types/strings.go; cat -n types/lifecycle.go`
7. `cd /home/user/w-a6d7aa89/internal && cat -n types/probe.go; cat -n types/http_get_action.go; cat -n types/tcp_socket_action.go; cat -n types/spec.go; cat -n types/tasks.go types/workflow*.go types/task_type.go; cat -n proc/proc.go proc/noop.go proc/host.go`
8. `cd /home/user/w-a6d7aa89/internal && cat -n proc/container.go; cat -n server.go | head -130`
9. `cd /home/user/w-a6d7aa89/internal && cat -n proc/kubernetes.go; cat -n log_writer.go func_writer.go`

10. `grep -rnE 'OnFailure"|RestartPolicy' internal --include=*.go` (checks finding 5; the same command line also added this entry with `sed -i` and printed the end of this file with `tail -4`)

`REPORT.md` was written with the file-writing tool, not a shell command.
