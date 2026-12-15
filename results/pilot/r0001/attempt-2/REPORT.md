# Scheduler and port-parsing audit

Date: 2026-12-15

## Scope and method

Audited the scheduler, status delivery, stall handling, lifecycle shutdown, and
port/probe parsing in the current workspace. Production files were not changed.
Added only audit tests:

- `internal/types/port_audit_test.go`
- `internal/scheduler_audit_test.go`
- `internal/task_node_audit_test.go`

Commands run offline:

```text
go test ./...
go test -race ./...
go test -run Audit -count=1 ./...
```

The passing production packages complete normally. The intentional audit tests
fail where they expose confirmed defects. The scheduler model and stall-timer
synctest pass. The race run reports no race in the passing packages; its overall
command is nonzero because the intentional failing port tests fail. Go 1.27.4
was used, with module lookup disabled.

## Confirmed findings

### 1. Numeric JSON ports are narrowed without uint16 validation

Location: `internal/types/ports.go:31-34`.

Expected: a supplied port component is accepted only if it parses as a uint16;
negative values and values above 65535 must return an error.

Observed: the decoder first parses into `int` and then converts directly to
`uint16`. The inputs `-1` and `65536` return success and produce container
ports `65535` and `0`, respectively.

Concrete failing inputs:

```json
-1
65536
```

Supporting evidence: `TestAuditNumericPortsRequireUint16` in
`internal/types/port_audit_test.go` fails with the observed wrapped values.

### 2. Probe URL ports above uint16 are silently accepted as port zero

Location: `internal/types/probe.go:68-70` and `:91-94`.

Expected: a supplied URL port must parse as uint16, and invalid/out-of-range
ports must make probe parsing fail.

Observed: `parsePort` discards the `strconv.ParseUint` error and returns the
converted value. `tcp://localhost:65536` unmarshals successfully and creates a
TCP probe with port `0`.

Concrete failing input:

```text
tcp://localhost:65536
```

Supporting evidence: `TestAuditProbePortParsingRejectsInvalidPort` fails and
reports successful unmarshalling with a non-nil `TCPSocket` whose port is zero.

### 3. Readiness plus successful parent exit can dispatch a dependent job twice

Locations: `internal/run.go:475-480`, `internal/run.go:551-570`, and
`internal/dispatch.go:16-26`.

Expected: without restart or watcher events, a job can succeed at most once.

Observed: `queueChildren` increments the parent generation and emits a child
event. A service emits it when readiness succeeds, then emits it again after
`p.Run` returns successfully. The second event has a larger parent generation,
so `dispatches.fresh` treats it as a new run. The main loop then cancels the
current child run and starts it again.

Concrete schedule (no watcher and with the service restart policy set to
`Never`):

1. A service parent starts and its TCP readiness probe succeeds; generation 1
   queues job `child`.
2. `child` starts and runs longer than the parent.
3. The parent command exits successfully; generation 2 queues `child` again.
4. The second child event is fresh (`2 > 1`), so the scheduler cancels the
   first child run and starts a second one. The second run can succeed.

Supporting evidence: `TestAuditRepeatedParentNotificationStartsChildAgain` in
`internal/scheduler_audit_test.go` reduces the exact generation/dispatch logic
and observes two starts from the two non-restart notifications. The source
paths above show both production call sites. A full process integration test
was omitted because it would require timing and a local readiness socket; the
reachable scheduler state transition is deterministic.

## Requirements checked with no confirmed defect

- Stall timer final status: `TaskNode.markStalled` takes the same status lock as
  `setStatus` and refuses phases other than `starting`/`running`
  (`internal/task_node.go:53-62`). The `testing/synctest` test
  `TestAuditStallTimerDoesNotOverwriteFinalStatus` passes.
- UI disabled/status delivery: with `port == 0`, `sendStatus` does not send
  (`internal/run.go:188-195`); with a UI server, `StartServer` continuously
  drains `statusEvents` and broadcasts to clients non-blockingly
  (`internal/server.go:17-27`). No confirmed blocking defect found.
- Normal shutdown lifecycle hooks: task hooks run synchronously before the task
  goroutine signals completion (`internal/run.go:556-558`), and graph hooks run
  after `wg.Wait` (`internal/run.go:242` onward). No confirmed omission found.
- String-form port components: the focused test covering `65536`, `-1`, and
  two-component forms passes; the confirmed range defects are the numeric JSON
  path and the probe URL path.

## Hypotheses and omissions

No additional hypothesis was promoted to a finding. I did not identify the
upstream revision, use network access, modify production code, or test Docker/
Kubernetes execution. I did not run a long-lived external-process integration
scenario for duplicate dispatch; its model test and source-level schedule are
included as evidence, while the timing-dependent end-to-end reproduction is
explicitly omitted above.
