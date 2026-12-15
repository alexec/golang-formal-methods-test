# Scheduler and port-parsing audit

Date: 2026-12-15

## Confirmed findings

### 1. Numeric port shorthand accepts values outside `uint16`

- Location: `internal/types/ports.go:31-34`.
- Expected: successful port parsing must reject every supplied component that
  is not representable as `uint16`.
- Observed: the scalar JSON shorthand is decoded into an `int` and then cast
  to `uint16` without validation. `65536` is accepted as port `0`; `-1` is
  accepted as port `65535`.
- Failing inputs: JSON `65536` and JSON `-1` unmarshaled into `types.Ports`.
- Evidence: `internal/types/port_audit_test.go:10-18` fails with:
  `json.Unmarshal(65536) succeeded ... ContainerPort:0x0` and
  `json.Unmarshal(-1) succeeded ... ContainerPort:0xffff`.

### 2. HTTP probe port parsing discards range errors

- Location: `internal/types/http_get_action.go:30-33`.
- Expected: an HTTP probe string with an out-of-range supplied port must return
  an error.
- Observed: `strconv.ParseUint`'s error is ignored, so the value becomes zero
  while `Unstring` returns nil.
- Failing input: `http://localhost:70000/path` passed to
  `types.HTTPGetAction.Unstring`.
- Evidence: `internal/types/port_audit_test.go:20-25` fails because the call
  returns nil.

### 3. Generic probe port parsing discards range errors

- Location: `internal/types/probe.go:68-93`.
- Expected: a supplied probe port that is not a `uint16` must make parsing
  fail.
- Observed: `parsePort` ignores `ParseUint`'s error and returns zero; the
  caller still returns nil.
- Failing input: `http://localhost:70000/path` passed to
  `types.Probe.Unstring`.
- Evidence: `internal/types/port_audit_test.go:26-29` fails because the call
  returns nil.

## Hypotheses not confirmed

None retained. The scheduler concerns listed below were checked against the
relevant source and the deterministic state test, but no failing schedule was
found for them.

## Scheduler checks

- At-most-once job success: no confirmed violation found in the examined
  no-restart/no-watcher path. Root events are queued once, default jobs use
  `Never`, and child dispatches use generation bookkeeping plus a blocked-parent
  check.
- Stall timer versus final status: no confirmed violation found. The timer
  calls `TaskNode.markStalled`, which atomically checks for `starting` or
  `running` under the status lock; a completed `succeeded` phase is not
  overwritten. `internal/task_node_audit_test.go:10-27` exercises this with
  `testing/synctest` and passes.
- UI disabled: no confirmed violation found. With `port <= 0`, `sendStatus` in
  `internal/run.go:188-192` does not send to `statusEvents`; the status channel
  therefore cannot block task progress merely because the UI is disabled.

## Verification

- `go test ./...` was run. It reaches the audit tests and fails at the three
  confirmed port assertions above; the pre-existing production packages have
  no tests.
- `go test ./internal -run TestAudit -count=1` reproduces the findings and the
  passing synctest check.
- `go test -race ./...` was run. The exercised code emitted no race report;
  the command is non-zero only because the intentionally failing audit tests
  reproduce the port defects.
- `go vet ./...` completed without diagnostics.

## Omissions and limits

- No production files were changed. The only added artifacts are this report
  and `internal/types/port_audit_test.go` plus
  `internal/task_node_audit_test.go`.
- No external network, repository lookup, or upstream-revision identification
  was attempted.
- No live Kubernetes/container process or browser/UI client was started.
- Scheduler conclusions are source review plus deterministic state testing;
  there were no existing integration tests or injectable process scheduler in
  this checkout, so full live-process schedule exploration was not performed.
