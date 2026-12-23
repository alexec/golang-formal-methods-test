# Audit of the workflow engine in `internal/`

Method: source review, then one Go test per suspected defect. The tests ran the real `RunSubgraph`,
real processes, HTTP probes, a fake Docker daemon and a fake Kubernetes API server, all with `-race`.
One test uses `testing/synctest`.

- **Each `TestAudit*` asserts the expected behaviour, so a FAIL is a reproduction.** The suite is meant to be red.
- `TestAuditControl`, the "changed user" control and the "control" manifest pass, so the harness itself works.
- No production file was changed. Tests are in `internal/audit_run_test.go`, `internal/audit_more_test.go`,
  `internal/proc/audit_test.go` and `internal/types/audit_test.go`.
- D1, D2, D3 (`Never` case), D4a, D6, D8, D9 and D11 were run 4 times and reproduced each time.
  The other findings were run once.
- `-race` found one data race (D28), and none in the scheduler paths that were exercised.
- "Expected" comes from the code's own comments and field docs. Where that is weak, the entry says so.

## Confirmed: high impact

### D1. Cancelling a host task sends SIGKILL at once; the grace period has no effect
- Where: `proc/host.go:35` (`exec.CommandContext`), against `stop` at `:68-88`.
- Expected: SIGTERM, then SIGKILL after `terminationGracePeriodSeconds` (default 3 s).
- Observed: `CommandContext`'s default cancel kills the group leader while `stop` is sending SIGTERM.
- Input: `sh: trap 'sleep 0.3; echo x > f; exit 0' TERM; while :; do sleep 0.05; done`, then cancel.
- Evidence: `TestAuditGracefulTerm`: 20 of 20 handlers did not finish; `Run returned signal: killed after 10.9ms`.

### D2. Child processes that ignore SIGTERM are leaked
- Where: `proc/host.go:64` and `:78-80`.
- Expected: the process group is killed after the grace period.
- Observed: `exited` closes when the *leader* exits, so `stop` returns before the group SIGKILL.
- Input: a leader with a background child that has `trap "" TERM` and redirected output; cancel after 1 s.
- Evidence: `TestAuditOrphan`: `child 1850 of the group still alive 4s after Run returned`.
  One run ended with `signal: terminated`, so this does not depend on D1.

### D3. A probe failure is overwritten with "cancelled": no restart, and exit status is success
- Where: `run.go:459-464`, `:473-474`, `:550-552`.
- Expected: `Probe` is documented as "it will be restarted if not [alive]". With `restartPolicy: Never`, an error is returned.
- Observed: the callback sets "failed" and cancels the run. The run then takes the `context.Canceled` branch,
  sets "cancelled" and returns before the restart and `onFailure` code.
- Input and evidence:
  - Liveness probe returning 500, `failureThreshold=1`: the service started once and stayed dead for the
    remaining 7 s, while kit kept running (`TestAuditLivenessRestarts`).
  - Readiness probe returning 500, `restartPolicy: Never`: the log says `exiting because task "s" failed`,
    then `RunSubgraph` returns `nil` (`TestAuditProbeFailureNeverReported`).

### D4. Children start before a service is ready
Three separate causes:
- **a. Stalled while starting** (`task_node.go:53-62`, `verified/phase/phase.go:10`, `run.go:303`). "starting"
  becomes "stalled", and a stalled service counts as up. Input: `s` has a closed port and `stalledTimeout: 300ms`;
  `c` depends on `s` and on a 1 s job. `c` ran and kit exited successfully (`TestAuditStalledStartingUnblocks`).
- **b. Readiness probe ignored without `ports`** (`run.go:493-498`). Only `Ports` is checked, so the service is
  "running" and its children are queued before the first probe. Input: a readiness probe that always returns 500
  and no ports. `c` ran at once (`TestAuditReadinessIgnoredWithoutPorts`).
- **c. The probe outlives the process** (`run.go:477`, `:504-512`). `ctx` stays live during the 3 s restart delay.
  Input: the process exits 1 while another process owns the port, `initialDelay=1s`. The phase went from "failed" to
  "running" with no process, and the child ran (`TestAuditDeadProcessMarkedRunning`).

### D5. One failed readiness probe restarts every dependent
- Where: `probe.go:45-55` and `run.go:469-471`.
- Expected: a failure below `failureThreshold` has no effect.
- Observed: any failure resets `successes`; the next success equals the threshold again, so the ready callback
  runs again, bumps the generation, and cancels and re-runs the children.
- Input: `failureThreshold=20`, only the 3rd probe returns 500.
- Evidence: `TestAuditReadinessBlipRestartsChildren`: `c` was cancelled and restarted right after the blip.
  It started 3 times in all; the second start is caused by D4b, the third by this defect.

### D6. A child runs twice when a parent has an `onSuccess` hook
- Where: `run.go:558-574`, `:430`, `:365-373`.
- Expected: one run of the child per completion of its parents.
- Observed: a parent is "succeeded" (non-blocking) before its hook runs, but its generation is bumped only afterwards.
- Schedule: `b` succeeds and its 1.5 s hook starts; `a` succeeds at 0.5 s; `c` starts; the hook ends and `b` queues `c`;
  the generation is newer, so the running `c` is killed and re-run.
- Evidence: `TestAuditChildRunsTwice`: `child ran 2 times, want 1`.

### D7. Changing an env value does not recreate the container
- Where: `proc/container.go:46-47`, `types/env_vars.go:35-41`, `types/strings.go:41-47`.
- Expected: a changed task gets a new hash and a new container.
- Observed: the hash is taken over the task's JSON, where env values are masked as `***` and string lists are joined
  with spaces. The old container is reused with the old values.
- Input: env `A=1` changed to `A=2`; also command `["echo","a b"]` changed to `["echo","a","b"]`.
- Evidence: `TestAuditContainerEnvChange`: no DELETE request for either change; the control (changed `user`) does send one.

### D8. `log: /dev/null` makes a successful job fail
- Where: `run.go:536`. The `Log` field doc explicitly allows `/dev/null`.
- Observed: `file.Sync()` returns EINVAL, which becomes the command's error.
- Input: `{sh: "echo hi", log: /dev/null}`.
- Evidence: `TestAuditDevNullLog`: `failed tasks: [a]`, `sync /dev/null: invalid argument`.

### D9. A task waiting for a semaphore is reported as failed on shutdown
- Where: `run.go:484-487`.
- Expected: "cancelled", and `nil` returned.
- Input: `semaphores: {x: 1}`, two `sleep 60` jobs that use `x`, cancel after 1 s.
- Evidence: `TestAuditSemaphoreShutdown`: `failed tasks: [a]`, `failed to acquire semaphore: context canceled`.
  By the code at `:269`, this also selects the graph `onFailure` hook.

### D10. Probes run while the task is still queued for its semaphore
- Where: `run.go:458-478` starts the probes; the semaphore is acquired at `:481`.
- Expected: `InitialDelaySeconds` is documented as counted "after the process has started".
- Input: a job holds the semaphore for 4 s; a service with `period=1s&initialDelay=1s&failureThreshold=2` waits for it.
- Evidence: `TestAuditProbeBeforeSemaphore`: the service failed after 2 s and never started, even after the semaphore was free.

## Confirmed: medium impact

### D11. A `Service` with `restartPolicy: Never` is killed as soon as it is running
- Where: `run.go:303-313`. Input: `{type: Service, restartPolicy: Never, sh: "sleep 2; echo done>>o"}`.
- Observed: "all requested tasks completed", and the service is killed within milliseconds (`TestAuditServiceNeverKilledWhenReady`).
  By the same code, `OnFailure` behaves the same way.
- The behaviour is confirmed, but the intent is not: a comment there says services are "complete when running".

### D12. A skipped service keeps kit running for ever
- Where: `run.go:311`. The comment at `:280` says kit can exit when all jobs are succeeded or skipped.
- Input: tasks `s` (Service) and `j` (job), skip `s`. Observed: still running 3 s after `j` finished (`TestAuditSkippedServiceHangs`).

### D13. Children of a job with `restartPolicy: Always` wait for the 3 s restart delay
- Where: `run.go:571-574`: `restart()` blocks before `queueChildren()`.
- Input: `a: {sh: "true", restartPolicy: Always}`, `c` depends on `a`. Observed: `c` still pending 2 s after `a` succeeded (`TestAuditAlwaysJobChildDelay`).

### D14. Edits inside a watched directory are skipped when `targets` is set
- Where: `types/task.go:179-187` uses only the directory's own mtime; the watcher (`run.go:127-139`) is recursive.
- Input: `watch: src, targets: out`, then rewrite `src/a`. Observed: the re-run is triggered, then "skipped" (`TestAuditWatchedDirTargets`).

### D15. A watched file saved by rename is not noticed
- Where: `run.go:161-178` handles only Write and Create, on a watch attached to the old inode.
- Input: `watch: f`, then write `f.tmp` and rename it over `f`, twice. Observed: no re-run (`TestAuditAtomicSaveWatch`). Many editors save this way.

### D16. A log file that cannot be created leaves a service dead
- Where: `run.go:514-518`. Input: `{type: Service, log: nodir/s.log, sh: "sleep 60"}`.
- Observed: "failed", but neither restarted nor exited for 5 s, although the policy is Always.
  Children had already been queued by `:497` (`TestAuditLogCreateFailure`).

### D17. A probe without an action crashes kit
- Where: `probe.go:42`; `types/task.go:17` (`Validate`) accepts it. Input: `readinessProbe: {periodSeconds: 1}`.
- Observed: `panic: probe not supported`. In kit this is in a goroutine without a recover (`TestAuditEmptyProbePanics`).

### D18. The probe loop ignores cancellation
- Where: `probe.go:18`, `:27`, `:30`, `:53-58`.
- **a.** The callback still runs after `ctx` is cancelled, so an old run can set the status of a newer one or mark a
  shut-down task failed. Input: cancel during an HTTP probe that then returns 500. Evidence: `callback(false, 500 ...) after ctx was cancelled`
  (`TestAuditProbeCallbackAfterCancel`). The effect on a newer run was not reproduced end to end.
- **b.** Sleeps are not interruptible: with a 1 h delay and a cancel at 1 s, it returned at `1h0m0s` of fake time (`TestAuditProbeSleepIgnoresCancel`, synctest).

### D19. TCP probes leak a connection each time
- Where: `probe.go:27`: the `net.Dial` result is dropped. Input: a TCP probe with a 1 s period.
- Evidence: `accepted 4 probe connections, 0 closed; fds 9 -> 17`; the test holds both ends (`TestAuditTCPProbeLeaksConns`).

### D20. Kubernetes shutdown can hang in the delete-wait loop
- Where: `proc/kubernetes.go:242-248`: exits only on NotFound, and ignores `ctx` and other errors.
- Input: a changed manifest whose object stays (for example, a finalizer), then cancel.
- Evidence: still looping 5 s after the cancel (`TestAuditK8sDeleteWaitIgnoresCancel`). `RunSubgraph` waits for `Run`, so kit would hang too.

### D21. Kubernetes manifest handling
- **a.** `:139-155`: an empty document fails the task. Input: a comment-only first document, or a trailing `---`.
  Evidence: `groupVersion shouldn't be empty` (`TestAuditK8sEmptyDoc`).
- **b.** `:192`, `:203`: a Deployment without `matchLabels` or template labels panics instead of returning an error:
  `assignment to entry in nil map` (`TestAuditK8sNoLabelsPanics`).

### D22. Container handling
- **a.** `proc/container.go:206`: all output is lost with `tty: true`, because a TTY log stream is not multiplexed.
  Evidence: `Unrecognized input header: 104`, empty output (`TestAuditContainerTTYLogs`, fake daemon that sends a raw stream).
- **b.** `:97`: `imagePullPolicy: IfNotPresent` pulls whenever the *container* is missing, without checking for the image.
  Evidence: `POST /images/create` with no image lookup before it (`TestAuditIfNotPresent`).

### D23. UI server
- **a.** `server.go:72-77`: with more than 100 tasks, `/events` blocks for ever on its own buffer. 100 tasks: 100 events; 101 tasks: 0 (`TestAuditEventsOver100Tasks`).
- **b.** `:120-134`: a log line over 64 KiB ends the log stream: `token too long` (`TestAuditLogTail`).
- **c.** `:119-149` with `run.go:514`: a re-run truncates the log, but the tail keeps its old offset, so new output does not appear until the file grows past it (`TestAuditLogTail`).
- **d.** `:121`: a line read before its newline arrives is sent as two events: `hel`, `lo` (`TestAuditLogTail`).
- **e.** `:171-173`: a UI port already in use panics; it runs in a goroutine (`run.go:202`), so it would crash kit (`TestAuditUIPortInUsePanics`).

## Confirmed: configuration parsing (`types/`)

### D24. Ports
- `ports.go:33`: `ports: 70000` is accepted as 4464, and `-1` as 65535.
- `ports.go:31-34`: a blank `ports:` becomes one port 0, which turns a job into a Service.
- `port.go:31`: `ports: [8080]` is rejected, although `ports: 8080` is accepted.
- `run.go:331`: a port without `hostPort` (such as `ports: 8080`) is printed as `http://localhost:0`; `GetHostPort()` is not used.
- Evidence: `TestAuditPorts`, `TestAuditHostPortPrinted`.

### D25. String lists (`strings.go`)
- `:28-30`: `"echo a\nb"` silently drops everything after the first line; `"echo  hi"` (two spaces) gives an extra empty argument.
- `:24-32`: a blank or empty `command:` is an error (`EOF`).
- `:41-47`: marshalling is lossy: `["sh","-c","echo hi"]` is read back as four items.
- `envfile.go:10`: `Envfile` does not inherit the `Strings` methods, so `envfile: .env` is rejected; only a list works.
- Evidence: `TestAuditStrings`, `TestAuditEnvfileString`.

### D26. `workingDir` is applied to the wrong paths
- `task.go:153`, `envfile.go:16`: an absolute envfile is joined to `workingDir`, giving `sub/home/...`.
- For a container task, `workingDir` is a path in the container, but it is used for the host envfile: `open /app/.env`.
- Evidence: `TestAuditWorkingDir`. By reading only: `run.go:122` and `task.go:180`, `:191` have the same join for `watch` and `targets`.

### D27. Invalid values are accepted silently
- `probe.go:80-87`: `period=500ms` becomes 5 s; `period=10` and `failureThreshold=abc` fall back to the defaults.
- `probe.go:91-94`: port 99999 becomes 65535.
- `http_get_action.go:44`: path `healthz` gives `http://localhost:8080healthz`.
- `task.go:204-206`: `type: service`, as spelled in the field's doc, passes `Validate` but is not treated as a Service (policy `Never`).
- `tasks.go:15-17`: duplicate names in the legacy list: the last one silently wins, although names "must be unique".
- Evidence: `TestAuditProbeParse`, `TestAuditTypeCase`, `TestAuditDuplicateLegacyNames`.

## Confirmed: low impact

### D28. Data race on a shared command slice
- Where: `proc/host.go:35`: `append(command[1:], h.Args...)` writes into the task's own backing array when it has spare capacity.
- Schedule: two concurrent runs of one task with a 3-item `command` list plus `args`, for example a hook shared by two tasks.
- Evidence: `WARNING: DATA RACE` at `host.go:35` (`TestAuditSharedCommandRace`). Both writers store the same values, so no wrong command was seen.

### D29. The graph `onFailure` hook does not run after a signal
- Where: `run.go:189`, `:269`. `verified/hook/hook.go:16` says that if a task failed, `onFailure` runs.
- Input: a failed task in its restart delay and a running service, then SIGINT.
- Evidence: `lifecycle hook failed: failed to start process: context canceled` (`TestAuditGraphHookOnInterrupt`).
- The behaviour is confirmed, but the intent is not: letting a signal stop hooks may be deliberate.

## Hypotheses (from reading only, not reproduced)

- H1. `proc/container.go:190-195`: the old run's `stop` looks the container up by *name* and is not waited for, so after a restart it could stop the new run's container.
- H2. `proc/container.go:62`: the `getContainer` error is overwritten, so a failed list is treated as "no container".
- H3. `proc/container.go:46`: the hash leaves out workflow-level env, envfile contents, volumes and the Dockerfile context, so changing them would reuse the old container.
- H4. `run.go:159`: `watcher.Errors` is never read. A queue overflow could block fsnotify and stop watching.
- H5. `run.go:168-172`: only the top level of a newly created directory tree is watched.
- H6. `server.go:160` and `run.go:246`: `wg.Add` can run at the same time as `wg.Wait` if shutdown is immediate.
- H7. `proc/kubernetes.go:306-310`, `:346-350`: separate `Load` and `Store` calls allow duplicate log tails and port-forwards.

## Checked, no defect found

- An unterminated last output line does reach the console (`TestAuditLastLineLost` passes); this suspicion was withdrawn.
- By reading only: cycle detection, subgraph selection, `IndexEq`, and `ForTask`/`ForGraph` selection.

## Limits

- Docker and Kubernetes were tested only against fakes. Real port-forwarding, pod logs and image builds were not run.
- `index.html` was not audited.
- Two early `cat` commands printed too much, and the tool harness saved that output outside this directory by itself.
  Those files were not opened; the sources were printed again in parts.

## Commands run

All from `/home/user/w-8cff8cdc` or a directory under it. `ENV` stands for this environment, which was sourced from `.audit/env.sh`:
`GOCACHE=$PWD/.audit/gocache GOTMPDIR=$PWD/.audit/tmp TMPDIR=$PWD/.audit/tmp GOPROXY=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local DOCKER_CONFIG=$PWD/.audit/dockercfg GOTELEMETRY=off`

1. `cat TASK.md && ls -laR . | head -80`
2. `cat -n run.go dag.go task_node.go; ls -R verified`
3. `cat -n` in a loop over `dispatch.go func_writer.go log_writer.go probe.go server.go terminal.go color.go util/*.go proc/{host,proc,noop,container}.go`
4. `cat -n` in a loop over `types/*.go` and `$(find verified -type f)`; `cat ../go.mod | head -40`; `go version`
5. `cat -n proc/kubernetes.go`
6. The files of 3 and 4 again with `cat -n`, in five smaller commands; also `head -30 ../go.mod; go version; id -u; which docker sleep setsid`
7. `mkdir -p .audit/{gocache,tmp,dockercfg}`; `cat > FILE <<EOF` for three test files and `.audit/env.sh`; `sed -i` on `internal/audit_run_test.go` to remove an unused stub and imports
8. `gofmt -l internal`; `ENV timeout 580 go vet ./internal/... | tail -30`
9. `gofmt -w internal/audit_run_test.go internal/proc/audit_test.go internal/types/audit_test.go`
10. `ENV timeout 590 go test -race -count=1 -timeout 120s ./internal/... > .audit/race.txt`; `grep -nE ... .audit/race.txt | cut -c1-420`
11. `sed -n ... .audit/race.txt | cut ...` (three times, to read the logs)
12. `cat > internal/audit_more_test.go <<EOF`
13. `ENV go test -race -count=1 -timeout 120s -run 'ReadinessIgnored|DeadProcess|LogCreate|GraphHook' ./internal > .audit/more.txt`; `cut -c1-200 .audit/more.txt`
14. `ENV go test -race -count=3 -timeout 120s -run 'ChildRunsTwice|FailureNeverReported|SemaphoreShutdown|StalledStarting|DevNull|ServiceNeverKilled|Control' ./internal | grep -E ...`
15. `ENV go test -race -count=3 -timeout 120s -run 'Graceful|Orphan' ./internal/proc | grep -E ...`
16. `cat > REPORT.md <<EOF`
17. `gofmt -l internal/audit_more_test.go; rm -rf .audit; find . -newer TASK.md -type f; sed -n '50,64p' internal/task_node.go; tail -3 REPORT.md`
