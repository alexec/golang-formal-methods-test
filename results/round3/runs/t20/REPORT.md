# Audit of the workflow engine under internal/

Method: code reading, then Go tests under `-race` (go1.27.5, offline). One test uses `testing/synctest`
(probe loop). `RunSubgraph` itself cannot run in a synctest bubble, because the fsnotify watchers and
child processes block in syscalls, so those tests use real time.
No production file was changed. The tests are in four new files:

- `internal/audit_run_test.go`, `internal/audit_run2_test.go`
- `internal/types/audit_types_test.go`
- `internal/proc/audit_proc_test.go` (Docker and Kubernetes run against fake HTTP API servers, not real daemons)

**A failing test means the defect is present.** Tests assert the expected behaviour, so `go test ./internal/...`
now fails. Three control tests pass (`TestAuditControlDiamond`, `TestAuditDockerControl`, `TestAuditK8sControl`).
"Expected" comes from field comments, code comments or messages in this tree. Where that is a matter of
judgement, the finding is in section B.

## A. Confirmed defects

### Scheduling

**A1. High. A dependent's restart (or watch) event is lost while a service parent is down.**
`internal/run.go:365-376`, `internal/dispatch.go:16-27`, `internal/task_node.go:47`
- Expected: once the parent recovers, the dropped run happens.
- Observed: the blocked event is discarded. When the service comes back it sends a `childEvent`, but `gen` only
  grows on "succeeded"/"skipped", never when a service becomes ready. `fresh` returns false, so the child never runs again and kit hangs.
- Schedule: service `s` crashes at t=2s and is back at t=5s. Job `c` (depends on `s`, `restartPolicy: OnFailure`) fails at 0.5s,
  its restart at 3.5s is blocked, `s` queues `c` at 5s, nothing runs.
- Evidence: `TestAuditLostRestartWhileServiceDown`: `ended=false, s ran 2, c ran 1`; the log shows `"c" is blocked by "s" (failed)`, then `queuing "c"`, then nothing.
  A watch event takes the same path (from the code; only the restart variant was run).

**A2. High. Only one of several tasks that watch the same file is re-run.** `internal/run.go:115-123, 172, 182`
- Expected: every task that watches the file re-runs.
- Observed: debounce timers are keyed by path only and shared by all tasks, so the last task to see the event stops the others' timers.
- Input: tasks `a` and `b`, both `watch: [src]`; write `src` once.
- Evidence: `TestAuditSharedWatchFile`: a ran 2 times, b ran 1 time.

**A3. High. A service with a readiness probe but no `ports` is "running" at once, and its children start before it is ready.** `internal/run.go:496-501`
- Expected: with a `readinessProbe`, children wait for it.
- Observed: the test is `t.Ports != nil`, not "has a readiness probe".
- Input: `s: {type: Service, sh: "sleep 60", readinessProbe: {tcpSocket: {port: <closed>}}}`, child depends on `s`.
- Evidence: `TestAudit2ReadinessProbeWithoutPorts`: child ran within about 2 ms and kit reported completion.

**A4. High. A service that stalls while still starting counts as up.**
`internal/verified/phase/phase.go:10`, `internal/task_node.go:59-64`, `internal/run.go:307-310`
- Expected: "stalled" reached from "starting" still blocks children and is not complete.
- Observed: `Blocked("stalled", service)` is false and the completion check treats "stalled" like "running", although the node remembers that it was starting.
- Schedule: `s` has a port that never opens and is silent past `stalledTimeout` (1s; default 30s). Job `a` ends at 2s. `child` depends on both.
- Evidence: `TestAudit2StalledWhileStartingUnblocks`: child ran and kit exited successfully.

**A5. Medium. A job with `restartPolicy: Always` queues its children only after the 3s restart delay and after its own restart event.** `internal/run.go:574-577`
- Expected: children are queued when the job succeeds.
- Observed: `restart()` sleeps 3s before `queueChildren()`.
- Input: `a: {sh: "sleep 0.1", restartPolicy: Always}`, `c` depends on `a`.
- Evidence: `TestAuditAlwaysJobQueuesChildren`: `a` succeeded at 0.1s, `c` started at 3.1s. See H1 for the related race.

**A6. Medium. Skipping a service means kit never exits.** `internal/run.go:305-317`
- Expected: a skipped task needs nothing more ("if all jobs are either succeeded or skipped, we can exit", line 284).
- Observed: a service defaults to policy "Always", so it is never removed from `pendingTasks`, even when skipped.
- Input: the only task `s` is a service and is in `tasksToSkip`.
- Evidence: `TestAudit2SkippedServiceNeverExits`: still waiting after 3s.

### Task lifecycle

**A7. High. A probe failure never restarts the task, and with policy Never it is reported as success.** `internal/run.go:474-491, 551-556`
- Expected: "A probe to check if the task is alive, it will be restarted if not" (`types/task.go:47`). With policy Never, kit exits with an error.
- Observed: the callback sets "failed" and cancels the run context. The run then sees `context.Canceled`, overwrites the phase with
  "cancelled" and returns without a restart or an onFailure hook.
- Input: service with an HTTP probe that starts to return 500, `periodSeconds: 1, failureThreshold: 1`.
- Evidence: `TestAuditLivenessFailureRestarts`, 4 subtests (liveness and readiness): with Always, 1 run and still 1 run 6s later;
  with Never, kit logs `exiting because task "s" failed` and then returns a nil error.

**A8. High. A probe that fails during the 3s restart delay cancels the restart.** `internal/run.go:482-492, 507-515`
- Expected: a crashed `Always` service restarts.
- Observed: the probes of the dead run continue until the restart. If one reaches its failure threshold first, it calls `cancel()` and `restart()` takes its `ctx.Done()` branch.
- Schedule: service becomes ready, exits with code 3, readiness probe (`periodSeconds: 1, failureThreshold: 1`) fails within 3s.
  The default thresholds (20 x 5s) do not trigger this.
- Evidence: `TestAuditProbeCancelsPendingRestart`: 1 run after 7s, phase stays "failed", kit hangs.

**A9. Medium. A late probe success overwrites "failed" and starts children of a dead service.** `internal/run.go:483-486`, `internal/probe.go:26-57`
- Expected: a probe result for a run whose process has exited is ignored.
- Observed: phase goes "failed" to "running", children are queued.
- Schedule: probe request sent at 1s, process exits 1 at 1.5s, the request is answered 200 at 3s, restart is due at 4.5s.
- Evidence: `TestAudit2LateProbeOverwritesFailure`: child ran, and kit exited successfully with `s` shown as "running".

**A10. High. Cancelling a task that waits for a semaphore marks it "failed".** `internal/run.go:463-466`
- Expected: cancellation gives "cancelled", as at line 553.
- Observed, two effects:
  1. Interrupt while `b` waits: kit returns `failed tasks: [b]` and runs the graph's `onFailure` hook. `TestAuditSemaphoreCancelOnShutdown` (one run).
  2. Editing a watched file while `b` waits: the re-run cancels the wait, `b` becomes "failed" with policy Never, and all of kit exits.
     `TestAuditSemaphoreCancelOnRerun`: a race with the new run; it passed in the first full run and failed in 4 of 6 repeats.

**A11. Medium. A requested service with policy Never or OnFailure is killed as soon as it is ready.** `internal/run.go:307-317`
- Expected: kit exits when tasks "completed" (its own message); a running service has not completed.
- Observed: "running" removes the service from `pendingTasks` unless the policy is Always.
- Input: `s: {type: Service, restartPolicy: Never, sh: "sleep 2; touch finished"}`.
- Evidence: `TestAuditServiceNeverKilledWhenReady`: kit exited after about 10 ms, `finished` never created. If this is intended, the message is wrong.

**A12. Low. A task that waits longer than `stalledTimeout` for a mutex or semaphore is not marked stalled later.** `internal/run.go:412, 450-469`
- Observed: the timer is armed before the wait, fires while the phase is "waiting", is ignored, and is only re-armed by output.
- Input: `stalledTimeout: 1s`, mutex held by another task for 2.5s, then 5s of silence.
- Evidence: `TestAuditStallAfterMutexWait`: no stall message.

### File watching and targets

**A13. High. Replacing a watched file by rename is missed, and so are all later writes.** `internal/run.go:155-159, 170-186`
- Expected: a changed file re-runs the task. Many editors save by writing a temporary file and renaming it.
- Observed: the watch is on the old inode; Rename/Remove events are not handled and the path is not added again.
- Input: `watch: [src]`; `mv src.tmp src`; then a normal write to `src`.
- Evidence: `TestAuditWatchAtomicReplace`: 1 run after the rename and 1 after the write (expected 2 and 3).

**A14. High. `Skip` ignores changes to files inside a watched directory.** `internal/types/task.go:178-187`
- Expected: skip only if targets are "newer than the watched files" (line 83).
- Observed: only the directory's own mtime is read, and editing a file does not change it. The edit triggers a re-run, which is then skipped.
- Input: `watch: [src]`, `targets: [out]`; mtimes: src/ -1h, out -1min, src/a now.
- Evidence: `TestAuditSkipWatchedDir`: `Skip()` is true.

### Process handling

**A15. High. Host processes get SIGKILL at once; the grace period is not honoured.** `internal/proc/host.go:35` against `56-61, 74`
- Expected: SIGTERM, then SIGKILL after `terminationGracePeriodSeconds` (default 3s).
- Observed: `exec.CommandContext` kills the leader when the context ends, at the same time as `stop` sends SIGTERM. `cmd.Cancel` is not set.
- Input: shell with a TERM trap that needs 0.5s to clean up.
- Evidence: `TestAuditHostGrace`: `Run` returned `signal: killed`, cleanup did not finish.

**A16. High. `Run` returns before the process group is dead, so kit can exit and leave orphans.** `internal/proc/host.go:56-62`
- Expected: when `Run` returns, the group is gone.
- Observed: the final group SIGKILL is in a goroutine that nobody waits for, and it sleeps for the grace period first.
- Input: task whose background child ignores SIGTERM and has its output redirected.
- Evidence: `TestAuditHostRunReturnsBeforeGroupIsDead`: child alive 200 ms after `Run` returned; it was killed later (zombie in `/proc`)
  only because the test process kept running. That kit itself leaves the orphan follows from this; it was not run as a binary.

**A17. Medium. The TCP probe never closes its connection.** `internal/probe.go:28`
- Evidence: `TestAuditProbeLeaksConnections` (synctest): after 50 probes, 50 connections still open and test process fds went from 10 to 110
  (both ends are in the test process). One descriptor leaks per probe in kit, and one in the service.

**A18. Medium. An HTTP probe has no timeout, so a hung service is never detected.** `internal/probe.go:31`
- Input: server answers the first request, then never answers. `periodSeconds: 1, failureThreshold: 1`.
- Evidence: `TestAudit2HungHTTPProbe`: no failure in 15s, 2 requests seen. The request also ignores the run context.

**A19. Low. Data race on the command slice when one hook runs twice at once.** `internal/proc/host.go:35`
- Observed: `append(command[1:], h.Args...)` writes into spare capacity shared by all copies of the task.
- Input: three jobs with the same `onSuccess: h`, `h: {command: [sh, -c, "true"], args: [x]}`.
- Evidence: `TestAudit2HookArgsRace`: `WARNING: DATA RACE`, host.go:35. Both writers store equal values, so no wrong output was seen.

**A20. Medium. The last line of output is lost on the console if it has no newline.** `internal/log_writer.go:25-32`
- Input: `sh: "printf LAST"`. Evidence: `TestAuditUnterminatedLastLine`: `LAST` is not on the console. The buffer is never flushed.

**A21. Medium. A UI port that is in use panics the whole process.** `internal/server.go:171-173`
- Expected: an error from `RunSubgraph`.
- Evidence: `TestAudit2PortInUsePanics`: `panic: listen tcp ...: address already in use`. Tasks run in their own process groups and nothing stops them on a panic.

**A22. Medium. `/events` hangs with more than 100 tasks.** `internal/server.go:72-77`
- Observed: all nodes are sent to a channel of capacity 100 before anything reads it.
- Evidence: `TestAuditEventsOver100Tasks`: 100 tasks answer, 101 tasks give no response in 2s.

**A23. Low. The `/logs/{task}` tail stops after a task re-runs.** `internal/server.go:119-149` with `internal/run.go:517`
- Observed: a new run truncates the file, but the reader keeps its old offset and sees nothing until the file is longer than before.
- Evidence: `TestAuditLogTailAfterTruncate`: `second` was not delivered.

### Containers (fake Docker API)

**A24. High. A failed image build is ignored.** `internal/proc/container.go:94`
- Observed: Docker reports build errors inside the 200 response stream; it is only copied to the output. The container then starts from whatever image has the tag.
- Evidence: `TestAuditDockerBuildError`: stream had `{"error":"RUN failed"}`, `Run` returned nil, 1 container start.
  The pull stream (line 141) is handled the same way (not tested).

**A25. High. A changed Dockerfile or build context is not rebuilt while the container exists.** `internal/proc/container.go:46-47, 78`
- Observed: the hash covers only the task definition, so a re-run (for example from `watch`) reuses the old container.
- Evidence: `TestAuditDockerRebuildOnSourceChange`: 1 build after the Dockerfile changed.

**A26. High. A change to workflow-level `env` does not reach an existing container.** `internal/proc/container.go:46-47, 65, 163-178`
- Observed: the hash leaves out the spec's env; the name conflict on create is ignored and the old container starts.
- Input: spec `env: {A: "1"}`, then `{A: "2"}`. Evidence: `TestAuditDockerSpecEnvChange`: container env is `[A=1]`.
  By the same code, spec `volumes` and envfile contents are left out too (not tested).

**A27. Medium. With `tty: true` all container output is lost.** `internal/proc/container.go:206`
- Observed: a TTY log stream is raw, but `stdcopy.StdCopy` expects multiplexed frames.
- Evidence: `TestAuditDockerTTY`: `Unrecognized input header: 104`.

**A28. Low. `imagePullPolicy: IfNotPresent` always pulls.** `internal/proc/container.go:97`
- Evidence: `TestAuditDockerIfNotPresent`: one pull, and no request that looks for a local image. Only "Never" is handled.

### Kubernetes (fake API server)

**A29. High. A Deployment or StatefulSet without `matchLabels` crashes kit.** `internal/proc/kubernetes.go:188-192`
- Observed: `NestedMap` returns a nil map when the field is absent, and the code writes to it.
- Input: Deployment with `selector: {matchExpressions: [...]}`. Evidence: `TestAuditK8sNoMatchLabels`: `panic: assignment to entry in nil map`.
  Missing template labels (199-203) follow the same pattern.

**A30. High. Shutdown hangs while kit waits for a resource to be deleted.** `internal/proc/kubernetes.go:242-248`
- Observed: the loop ends only on NotFound. After cancellation every Get fails with a context error, so it never ends, and `wg.Wait()` blocks kit's exit.
- Schedule: changed manifest, object kept by a finalizer, then cancel. Evidence: `TestAuditK8sDeleteWaitIgnoresCancel`: not returned 6s after cancel.

**A31. Medium. An empty or comment-only YAML document fails the task.** `internal/proc/kubernetes.go:139-155`
- Input: `# header`, `---`, then a valid ConfigMap. Evidence: `TestAuditK8sEmptyDocument`: `groupVersion shouldn't be empty`.

### Configuration

All in `internal/types/audit_types_test.go` unless another test is named.

**A32. Medium. Out-of-range integer ports wrap silently.** `internal/types/ports.go:31-33`.
`ports: 70000` becomes 4464 and `ports: -1` becomes 65535. The string `"70000"` is rejected. (`TestAuditPortOverflow`)

**A33. Medium. An empty `ports:` turns a job into a service on port 0.** `internal/types/ports.go:31-33`.
JSON null decodes into an int without an error, giving `[{0 0}]`. (`TestAuditNullPorts`)

**A34. Low. An empty string-list field is an error.** `internal/types/strings.go:24-33`.
`dependencies:` (null) gives `failed to read string ...: EOF`; null should be a no-op. (`TestAuditNullStrings`)

**A35. Medium. Only the first line of a multi-line string command is used.** `internal/types/strings.go:28-30`.
`command: |` with `echo a` and `echo b` gives `["echo" "a"]` and no error. (`TestAuditMultilineCommand`)

**A36. Medium. `type: service` is accepted but does not behave as a service.** `internal/types/task_type.go:6-7`, `internal/types/task.go:17-33, 37`.
The field comment documents `"service" or "job"`, but the constants are `Service`/`Job` and `Validate` does not check.
The task ran once as a job with policy Never, and kit exited. (`TestAuditLowercaseType`)

**A37. Low. Probe URL parameters are changed or ignored silently.** `internal/types/probe.go:80-87`.
`period=500ms` becomes 0 and so the 5s default, `initialDelay=1500ms` becomes 1s, `failureThreshold=abc` becomes the default 20. (`TestAuditProbeURL`)

**A38. Low. Probe HTTP targets are built wrongly.** `internal/types/probe.go:72-76`, `internal/types/http_get_action.go:43-45`.
The query of `http://localhost:80/h?full=1` is dropped, and `path: healthz` gives `http://localhost:80healthz`. (`TestAuditProbeURLQueryAndPath`)

**A39. Low. The "all requested tasks are running" list prints port 0.** `internal/run.go:335`.
It uses `port.HostPort`, not `GetHostPort()`; `ports: 8080` prints `http://localhost:0`. (`TestAuditHostPortMessage`)

**A40. Low. A task name with a slash always fails.** `internal/run.go:75, 109, 517`.
`build/api` gives `open logs/build/api.log: no such file or directory`; the name is accepted by validation. (`TestAudit2SlashInName`)

## B. Observed, but the intent is unclear

- **B1.** When a service exits with success, its children run a second time (`run.go:577`, `task_node.go:47`).
  `TestAudit2ServiceExitRerunsChild`: child ran 2 times.
- **B2.** `ports: [8080]` is rejected although `ports: 8080` works (`types/port.go:31-34`). `TestAuditPortsIntList`.
- **B3.** `envfile: .env` is rejected; only a list works, because `Envfile` does not inherit the `Strings` decoder (`types/envfile.go:10`).
  The other string-list fields accept a plain string. `TestAuditEnvfileString`.

## C. Hypotheses (from reading only, not reproduced)

- **H1.** A5's order (restart event before child event) can starve a child: if the new run of the parent sets "waiting" before the main loop
  reads the child event, the child is blocked. In the A5 test the child was dispatched in all 4 cycles.
- **H2.** `watcher.Errors` is never read (`run.go:165-188`); an inotify error may block the watcher.
- **H3.** Files made in a new directory before it is added to the watcher are missed, as are nested directories from `mkdir -p` (`run.go:178-181`).
- **H4.** A semaphore configured with 0 seats blocks its tasks for ever, without validation (`util/key_sema.go:23-27`).
- **H5.** `StartServer` calls `wg.Add(1)` in its own goroutine (`run.go:206`, `server.go:160`), which can race with `wg.Wait()` on a very early shutdown.
- **H6.** Container log and port-forward guards use separate Load and Store (`kubernetes.go:306-310, 346-350`), so two informer events can start duplicates.
- **H7.** Manifests are sorted per file only (`kubernetes.go:131-148`), so a Namespace in a later file is created too late.
- **H8.** If cancellation lands between container start and the log request, `Run` returns without waiting for the container to stop (`container.go:187-204`).
- **H9.** A lifecycle hook that names an unknown task, or a volume mount that names an unknown volume, is found only at run time or ignored (`run.go:599-603`, `container.go:242-251`).

## D. Limits

- About 11 of the 30 minutes were used. Real Docker, a real cluster, port-forwarding, the UI page and macOS/Windows were not tested.
- Except for A10, each test was run once or twice; there was no long stress run.
- `-race` reported only A19.

## E. Commands run

`$W` is this directory. `ENV` stands for `. .tmp/env.sh`, which set `GOCACHE=$W/.gocache TMPDIR=$W/.tmp GOPROXY=off GOTOOLCHAIN=local GOFLAGS=-mod=readonly`.
The build cache and temporary files were deleted at the end.

**Scope error:** command 18 ran `go clean -cache` without `ENV`, so it cleared the user's default Go build cache, outside this
directory, and not the local one. This broke the "work only inside this directory" rule. That command does not touch the module cache or
sources; the next Go builds that used that cache will be slower. Nothing else outside this directory was changed by a command of mine.

The output of one `cat` was too long and the agent harness saved it outside this directory by itself; that file was not opened, and the sources were printed again in parts.

1. `cat TASK.md; ls -laR . | head -80`
2. `date; cat -n internal/run.go`
3. `for f in color dag dispatch func_writer log_writer probe server task_node terminal util/key_lock util/key_sema proc/host proc/noop proc/proc; do cat -n $f.go; done; cat ../go.mod | head -30; go version`
4. `for f in types/*.go $(find verified -type f); do cat -n $f; done` (then again in three parts, with `find . -name '*_test.go'`)
5. `cat -n proc/container.go; cat -n proc/kubernetes.go`
6. `mkdir -p .gocache .tmp`, and `cat > FILE <<EOF` for the test files and `.tmp/env.sh`
7. `ENV; time timeout 500 go vet ./internal/... | tail -30`
8. `ENV; go test -race -timeout 120s ./internal/types ./internal/proc > .tmp/tp.txt; cut -c1-600`
9. `ENV; go test -c -race -o .tmp/i.test ./internal`
10. `ENV; go test -race -timeout 120s ./internal > .tmp/i.txt; grep -nE ... .tmp/i.txt`
11. `sed -n 62,160p .tmp/i.txt; sed -n 173,223p .tmp/i.txt; grep -c 'DATA RACE' .tmp/i.txt`
12. `python3 -` (edit of `audit_proc_test.go`: print `/proc/PID/stat`; wait 500 ms before the cancel in the delete-wait test, which had passed at first because the cancel hit the DELETE request)
13. `ENV; go test -race -timeout 120s -v -run 'HostRun|DeleteWait' ./internal/proc | tail -20`
14. `.tmp/i.test -test.timeout 120s -test.run SemaphoreCancelOnRerun -test.count 6 | grep -E ...`
15. `cat > internal/audit_run2_test.go <<EOF`, `cat >>` to the other two test files
16. `ENV; go test -race -timeout 120s -run Audit2 ./internal > .tmp/i2.txt; cut -c1-260 .tmp/i2.txt`
17. `ENV; go test -race -timeout 60s -run 'QueryAndPath|IfNotPresent' ./internal/types ./internal/proc`
18. `pgrep -af w-a370b42f; go clean -cache; rm -rf .gocache .tmp; ls -A; find . -type f -newer TASK.md`
19. `cat > REPORT.md <<EOF`
20. `sed -i` and `python3 -` on `REPORT.md` (corrections, and the scope error note)
