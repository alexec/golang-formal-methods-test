# Audit report: Staticcheck, golangci-lint, GCatch

## Result in short

- The tools directly revealed **3 defects** (A1–A3). All three are confirmed with tests.
- The tools flagged the line or statement of **9 more defects** (B1–B9), but for a different or generic reason. Reading the code found the defect. Tests confirm all nine.
- **14 further defects** (C1–C14) were found by reading. No diagnostic points at them, so they **do not meet the rule "every finding must start from a tool diagnostic"**. They are listed separately, and should not be credited to the tools.
- **GCatch was not run.** It is not installed or in the module cache, and the task is offline. There are no GCatch results, positive or negative.
- Nothing qualifies as "found by reading, confirmed by tool": no tool output confirmed a behaviour. All confirmation comes from Go tests.

The source was read at about the same time as the tools ran. "Found by tool" therefore means that the diagnostic text itself states the fault, not that it was seen strictly first.

## Tools

| Tool | Version | Result |
|---|---|---|
| Staticcheck | 2026.2.2 (0.8.2), `-checks all` | Excluding ST* style checks: 5 diagnostics. 1 real defect (SA4006), 2 unused functions (U1000), 2 deprecated types (SA1019) |
| golangci-lint | 2.14.0, `--default all`, no issue limits | 763 issues, mostly style (wsl 208, nlreturn 102, revive 78). Full output: `audit/golangci-lint.txt` |
| GCatch | not available | not run |

Evidence tests: `internal/audit_test.go` and `internal/proc/audit_test.go`. Each asserts the expected behaviour, so **a failing test confirms the defect**. `TestAuditAlwaysJobChildrenLate` only logs, and passes. Docker and Kubernetes tests use fake local HTTP servers, not a real daemon or cluster.

## A. Found by tool (confirmed)

### A1. Error from the container lookup is discarded — `internal/proc/container.go:62`
- Diagnostic: Staticcheck SA4006 "this value of err is never used"; also ineffassign.
- Input: container `a` exists with an old configuration hash. The first `ContainerList` call returns HTTP 500, later calls succeed.
- Expected: `Run` returns the lookup error.
- Observed: the lookup counts as "no container". Create returns 409, which `ignoreConflict` hides, and the **stale container is started**. Calls: `list500,create409,start`; error nil.
- Evidence: `TestAuditContainerListError`.

### A2. Integer port is truncated to 16 bits — `internal/types/ports.go:33`
- Diagnostic: gosec G115 "integer overflow conversion int -> uint16".
- Input and observed: `ports: 65616` gives port 80, `70000` gives 4464, `-1` gives 65535. No error.
- Expected: an error, as the string form `"70000"` already gives.
- Evidence: `TestAuditPortsOverflow`.

### A3. HTTP probe has no timeout and ignores cancellation — `internal/probe.go:30`
- Diagnostic: noctx "net/http.Get must not be called. use net/http.NewRequestWithContext".
- Input: a server that accepts the connection but never answers; `periodSeconds: 1, failureThreshold: 1`.
- Expected: a failure within a few seconds, and a loop that stops on cancel.
- Observed: no failure after 12 s, and the loop was still blocked 3 s after cancel. A hung service, the main case for a liveness probe, is never detected.
- Evidence: `TestAuditProbeHTTPHang`.

## B. Diagnostic on the same code, defect found by reading (confirmed by test)

Classification for all of B: **reading only**. The diagnostic was a starting point; it does not describe the defect.

### B1. Cancelled host process is killed at once, with no grace period — `internal/proc/host.go:35`
- Diagnostic: gosec G204 on this statement (its concern is command injection).
- Cause: `exec.CommandContext` sends SIGKILL to the process when the context ends. This races with, and defeats, the SIGTERM and grace period in `stop`. `cmd.Cancel` is not set.
- Input: a shell with a TERM trap that needs 0.3 s; grace period 3 s; cancel.
- Expected: the handler completes. Observed: `signal: killed` after 61 ms, handler did not complete.
- Evidence: `TestAuditHostGracefulStop`.

### B2. TCP probe never closes its connections — `internal/probe.go:27`
- Diagnostic: noctx on `net.Dial`.
- Input: TCP probe with a 1 s period against a listener.
- Expected: 0 open connections after the loop ends. Observed: 4 of 4 still open. They stay open until the garbage collector happens to release them. This is the default readiness probe for every service with ports.
- Evidence: `TestAuditProbeConnClosed`.

### B3. Late stop from one run stops the next run's container — `internal/proc/container.go:190-195`
- Diagnostics: gosec G118 (line 190) and contextcheck (line 192), about `context.Background`.
- Schedule: run 1's container exits by itself; `restart()` cancels run 1 and queues run 2; run 2 starts the same-named container; run 1's stop goroutine then finds the container **by name** and stops it.
- Expected: run 1 cannot affect run 2. Observed: `create,start,create409,start,stop`, with run 2 not cancelled.
- Evidence: `TestAuditContainerLateStop`. The test delays run 1's lookup by 700 ms to force the order; how often this occurs in practice was not measured.

### B4. Container is not recreated when workflow environment changes — `internal/proc/container.go:46-47`
- Diagnostic: errchkjson on the `json.Marshal` that feeds the hash.
- Cause: the hash covers only the `Task`, not the workflow `env`.
- Input: run with workflow env `A=1`, then with `A=2`.
- Expected: container removed and recreated. Observed: `create,start,create409,start`; the old container is reused.
- By the same code, envfile contents, volume host paths and Dockerfile contents are also outside the hash. Those variants were not tested.
- Evidence: `TestAuditContainerHashIgnoresSpecEnv`.

### B5. Failed image build is treated as success — `internal/proc/container.go:88-96`
- Diagnostic: errcheck on `resp.Body.Close` (line 92).
- Cause: Docker reports build errors inside the HTTP 200 stream, which is only copied to the output.
- Input: a build stream ending in `{"error":"RUN false: exit 1"}`.
- Expected: `Run` returns the build error. Observed: `build,create,start`, error nil. An older image with the same tag would run silently. `ImagePull` (line 141) has the same pattern; not tested.
- Evidence: `TestAuditContainerBuildError`.

### B6. Output of `tty: true` containers is lost — `internal/proc/container.go:206`
- Diagnostic: errcheck on `logs.Close` (line 205).
- Cause: TTY logs are a raw stream, but `stdcopy.StdCopy` expects the multiplexed format.
- Input: `tty: true`, container prints `hello from tty`.
- Expected: the text appears. Observed: empty output and `Unrecognized input header: 104`.
- Evidence: `TestAuditContainerTTYLogs`.

### B7. Manifest splitting drops or rejects documents — `internal/proc/kubernetes.go:139`
- Diagnostic: modernize stringsseq on this line (a performance hint).
- Input 1: two documents separated by `--- ` (trailing space), `--- # comment`, or with CRLF line ends. Expected: 2 objects created. Observed: **1 created, no error**.
- Input 2: a valid file that ends with `---`. Expected: success. Observed: `groupVersion shouldn't be empty`.
- Evidence: `TestAuditK8sSeparatorVariants`, `TestAuditK8sTrailingSeparator`.

### B8. More than 100 tasks blocks the UI event stream — `internal/server.go:78-88`
- Diagnostic: mnd "Magic number: 100" (line 78).
- Cause: the initial state goes into a channel of capacity 100 before anything reads it.
- Input: 101 tasks in the graph; `GET /events`.
- Expected: a stream. Observed: no response in 2 s; 100 tasks works. The handler goroutine stays blocked even after the client leaves.
- Evidence: `TestAuditEventsManyTasks`.

### B9. UI port already in use crashes kit — `internal/server.go:177-178`
- Diagnostic: noinlineerr on line 177 (style only).
- Input: another process listens on the UI port.
- Expected: an error and orderly shutdown. Observed: `panic: ... address already in use`. `RunSubgraph` calls this in its own goroutine, so nothing can recover it.
- Evidence: `TestAuditServerPortInUse`.

## C. Reading only, no relevant diagnostic (confirmed by test; outside the task's rule)

At most, generic style or complexity warnings fall on or near these lines (for example gocognit 373 on `RunSubgraph`).

| # | Location | Input or schedule | Expected | Observed | Test |
|---|---|---|---|---|---|
| C1 | `run.go:477-482`, `556-559` | Service whose liveness probe fails | Restart, as the `LivenessProbe` comment says | Phase goes `failed` then `cancelled`; 1 start in 9 s, never restarted | `TestAuditLivenessRestarts` |
| C2 | `run.go:501-503` | Service with no ports but a readiness probe that never passes; dependent `b` | `b` waits | `b` runs at once | `TestAuditPortlessReadiness` |
| C3 | `probe.go:45-54`, `run.go:486-489` | One HTTP 503 with `failureThreshold: 5`, then success | Children undisturbed | Ready callback fires again and restarts the running child. The child started 3 times: one extra start is from C2, one from this defect | `TestAuditReadinessBlip` |
| C4 | `task_node.go:53-63`, `verified/phase/phase.go:10` | `db` is silent past its stall timeout while `starting`; `app` depends on `db` and `mig` | `app` waits for `db` | Phase `stalled` does not block; `app` runs when `mig` ends | `TestAuditStalledStartingBlocks` |
| C5 | `run.go:213-222` | Stall timeout 2 s; `b` starts at 1.5 s and runs 1 s; `c` starts at 2.5 s and is silent 4 s | `b` not stalled, `c` stalled | Reversed: the clock starts with kit, not with the task | `TestAuditStallClock` |
| C6 | `run.go:466-468` | Interrupt while a task waits for a semaphore | Clean exit | `failed tasks: [a]`; an `onFailure` graph hook would also be selected | `TestAuditSemaphoreShutdown` |
| C7 | `run.go:161-170`, `177-184` | Source file changes, then the task's target is written 30 ms later | Re-run | The target event replaces the pending source event and is then ignored; the change is lost. Control without the target write re-runs | `TestAuditWatchTargetMasksSource` |
| C8 | `types/task.go:179-187` | `watch: src` (directory), `src/f` newer than the target | Task runs | Task skipped; only the directory's own mtime is checked. `watch: src/f` is correct | `TestAuditSkipDirectory` |
| C9 | `types/task.go:17-33`, `214-217`, `types/task_type.go:6-7` | `type: service`, the spelling in the field's comment | A service, or a validation error | Accepted but treated as a non-service with restart policy `Never` | `TestAuditLowercaseType` |
| C10 | `run.go:334` | `ports: 40959` | `http://localhost:40959` | `http://localhost:0`; uses `HostPort`, not `GetHostPort()` | `TestAuditPortURL` |
| C11 | `run.go:577-580` | Job with `restartPolicy: Always` succeeds; it has a child | Child starts at once | Child is queued only after the 3 s restart delay | `TestAuditAlwaysJobChildren` |
| C12 | `host.go:57-62`, `run.go:249` | Child process ignores SIGTERM and has redirected output; interrupt | No task process outlives kit | `RunSubgraph` returns while the child is alive. Nothing waits for the goroutine that sends the final SIGKILL, so if kit exits then, the child is orphaned | `TestAuditOrphan` |
| C13 | `kubernetes.go:242-248` | Changed object with a finalizer, so deletion does not finish; cancel | `Run` returns | Still looping 5 s after cancel. Any error except NotFound, including cancellation, repeats the loop, so shutdown hangs | `TestAuditK8sDeleteWaitCancel` |
| C14 | `kubernetes.go:192`, `203` | Deployment without `spec.template.metadata.labels` | An error | `panic: assignment to entry in nil map`. Line 192 has the same pattern for `matchLabels` (not tested) | `TestAuditK8sNoTemplateLabels` |

Paths in this table are relative to `internal/`; `host.go` and `kubernetes.go` are in `internal/proc/`.

## Hypotheses and unclear intent (not confirmed defects)

1. **Behaviour reproduced, intent unclear.** A service with `restartPolicy: OnFailure` makes kit exit as soon as the service is `running`, which stops it (`run.go:314-325`, `TestAuditServiceOnFailure`). A comment says services are "complete when running", so this may be deliberate.
2. **Behaviour reproduced, intent unclear.** A host job that exits 0 but leaves a background child holding stdout is reported as failed with `exec: WaitDelay expired before I/O complete` (`host.go:39`, `TestAuditHostBackgroundChild`).
3. With `restartPolicy: Always`, the restart event is sent before the child event (`run.go:577-580`). If the new run starts first, the child could be found blocked. One 12 s-limit run did not show this.
4. `watcher.Errors` is never read (`run.go:155-186`). The fsnotify send on that unbuffered channel blocks, so an event-queue overflow could stop file watching permanently.
5. A watch or parent event that arrives while a task is `starting` is discarded (`run.go:381`), so that change could be missed.
6. Kubernetes port-forward and log tail use a separate `Load` then `Store` (`kubernetes.go:306-310`, `346-350`); two pod events at once could both pass.
7. `StartServer` calls `wg.Add` from its own goroutine (`server.go:166`), which could race with `wg.Wait` on a very early shutdown.
8. `/logs/{task}` uses a default `bufio.Scanner`, so a line over 64 KiB should end the stream (`server.go:126-140`).

## Diagnostics examined and not reported as defects

- gosec G115 at `kubernetes.go:337`: Kubernetes limits container ports to 1–65535.
- contextcheck at `run.go:272` and `568`: the code comment documents that hooks deliberately use a separate context.
- U1000 `execInContainer` (two copies): dead code, no behaviour effect.
- SA1019: deprecated Docker types, used only in that dead code.
- gosec G404, G301, G304, G112, and the forcetypeassert and other errcheck items: no failing input identified.

## What the tools could not handle, and why

- **GCatch**: not installed, and could not be fetched offline. Its target is blocking bugs on channels and locks, so the shutdown and channel findings (B8, hypothesis 4) are where its result is missing. Whether it would have found them, or could load a Go 1.26 module, is unknown.
- **Phase and scheduling logic (C1–C7, C11)**: phases are strings passed through channels and closures. Neither linter models the state machine, event order or timers.
- **Process and time semantics (B1, C12)**: no enabled check knows that `CommandContext` kills immediately, or that a goroutine is not awaited.
- **External protocols (B4–B7)**: Docker stream errors, TTY log format and YAML separators are outside the Go type system.
- **Resource leaks (B2)**: the discarded connection is written `_, err = net.Dial(...)`. No enabled check reported it as unclosed; only noctx fired, for another reason.
- **nil map write after a library call (C14)** and **documentation mismatch (C9)**: not reported by any enabled check.
- **Noise**: 763 golangci-lint issues produced 3 defects directly. With `all` linters, some diagnostic sits near almost any line, so "a diagnostic was nearby" is weak evidence of tool contribution. This is why section B is classified as reading only.

## Limits of this audit

- The race detector was not used; it is not one of the named tools.
- Timing tests ran once in their final form. They were not repeated to measure flakiness.
- Production files were not changed. Created: `REPORT.md`, `audit/golangci-lint.txt`, `internal/audit_test.go`, `internal/proc/audit_test.go`. Temporary caches were inside this directory and were removed.
- The command runner automatically saved some long command output outside this directory. Those files were not opened; the sources were read again in place.

## Commands run

All were run in this directory. Long file lists are shortened with `...`; environment for Go commands: `TMPDIR=$PWD/.tmp GOPROXY=off GOCACHE=$PWD/.cache/go XDG_CACHE_HOME=$PWD/.cache`.

```
cat TASK.md; ls -laR . | head -80
head -20 go.mod; find internal/verified -type f | xargs wc -l; cat -n internal/run.go
mkdir -p .tmp .cache
ls $(go env GOPATH)/bin; go version; which golangci-lint GCatch gcatch staticcheck; golangci-lint version
go build ./...
go vet ./...
staticcheck -checks all ./...
golangci-lint run --default all --max-issues-per-linter 0 --max-same-issues 0 ./... > .tmp/gl.txt
tail -110 .tmp/gl.txt
ls $(go env GOMODCACHE)/github.com | grep -i -E 'gcatch|system-pclub'      (twice; no match)
cat -n internal/... (all Go files under internal/, twice, in sections)
staticcheck -version
staticcheck -checks 'all,-ST*' ./...
ls -la .tmp; tail .tmp/gl.txt; git status --short                          (not a git repository)
which -a golangci-lint; grep ... .tmp/gl.txt                               (by linter, then by file and line)
go list -m -f '{{.Dir}}' github.com/fsnotify/fsnotify; grep -n 'sendError\|Errors' <module cache>/backend_inotify.go
which docker sh
cat > internal/proc/audit_test.go; cat > internal/audit_test.go
go test ./internal/proc -run Audit -count=1
go test ./internal -run Audit -count=1 -timeout 115s
python3 (edit the two audit test files)
go vet ./internal/...
go test ./internal/proc -run SeparatorVariants -count=1 -v
go test ./internal -run 'Audit(Watch|Portless|AlwaysJobChildrenLate|Orphan|ServerPort)' -count=1 -v -timeout 90s
mkdir -p audit; mv .tmp/gl.txt audit/golangci-lint.txt; rm -rf .tmp .cache; ls -la; pgrep -fa 'sleep (8|60)'; date -u
cat > REPORT.md
```
