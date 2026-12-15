# Scheduler and port parsing audit

Audit was performed offline. Production files were not changed. The added
evidence tests are [audit_port_test.go](audit_port_test.go) and
[internal/audit_synctest_test.go](internal/audit_synctest_test.go).

## Confirmed findings

### 1. Scalar `Ports` JSON silently wraps out-of-range integers

Location: [internal/types/ports.go:31-34](internal/types/ports.go:31).

Expected: a port outside the representable range must be rejected, or at
least handled consistently with `Port` JSON parsing. Observed: scalar JSON is
decoded into an `int` and cast to `uint16` without validation.

Concrete inputs:

* `-1` is accepted as `ContainerPort: 65535`.
* `65536` is accepted as `ContainerPort: 0`.

Evidence: `TestPortsJSONRejectsOutOfRangeNumbers` in
[audit_port_test.go:22-29](audit_port_test.go:22) fails with both values. The
same test confirms that array forms are rejected, making scalar and array
syntax inconsistent.

Impact: configuration can silently target a different port, including port
zero, instead of reporting invalid input.

### 2. `Ports.UnmarshalJSON` appends instead of replacing

Location: [internal/types/ports.go:20-28](internal/types/ports.go:20) and the
corresponding append loop at lines 40-45.

Expected: unmarshalling a new JSON value into an existing slice replaces its
contents, as normal `encoding/json` slice unmarshalling does. Observed: every
accepted representation appends to the existing `Ports` value.

Concrete input/state: start with `Ports{{ContainerPort: 80}}`, then unmarshal
`["443"]`. The result is `[80, 443]`; expected result is `[443]`.

Evidence: `TestPortsJSONReplacesExistingValue` in
[audit_port_test.go:46-54](audit_port_test.go:46) fails and prints the two
entries. Reusing a workflow/task object and unmarshalling a replacement can
therefore retain stale port mappings.

### 3. Probe port overflow is silently converted to port zero

Location: [internal/types/probe.go:68-70](internal/types/probe.go:68) and
[internal/types/probe.go:91-94](internal/types/probe.go:91).

Expected: an invalid or out-of-range port in a probe string must return an
error. Observed: `parsePort` discards `strconv.ParseUint`'s error and returns
the zero value.

Concrete input: `tcp://localhost:65536`.

Observed result: `Probe.Unstring` returns nil and creates a TCP probe with
port `0`. Evidence: `TestProbeStringRejectsOutOfRangePort` in
[audit_port_test.go:56-61](audit_port_test.go:56) fails.

Impact: readiness/liveness probing can be directed at port zero while the
workflow accepts the configuration as valid.

### 4. Explicit service with an empty port list can block dependants

Location: [internal/run.go:451-457](internal/run.go:451).

Expected: an explicitly declared service with no ports should be treated like
the documented no-port service case and become `running` immediately. The
task model says the explicit service type is needed for a service that does
not listen on ports ([internal/types/task.go:37-40](internal/types/task.go:37)).

Observed schedule/input: a task with `type: "Service"` and `ports: []`, with
a long-running command and a dependent task. `Ports` is non-nil, so the
scheduler sets the service to `starting`. `GetReadinessProbe` returns nil for
the empty list ([internal/types/task.go:103-113](internal/types/task.go:103)),
so no readiness callback can set it to `running` or queue the dependent. The
dependent remains blocked while the service runs.

Evidence: `TestExplicitServiceWithEmptyPortsIsReadyWithoutAProbe` in
[audit_port_test.go:31-44](audit_port_test.go:31) establishes the relevant
state (`Ports != nil` and no readiness probe); the scheduler branch at the
location above establishes the resulting schedule. The omitted `ports` case
takes the `running`/`queueChildren` branch, demonstrating the nil/empty
representation discrepancy.

## Hypotheses / not confirmed

* `Ports.Less` compares raw `HostPort` rather than `GetHostPort`, so sorting
  can order defaulted ports incorrectly. I found no production call site that
  sorts `Ports`, so this was not counted as an operational finding.
* File-watcher timer callbacks send to `events` without selecting on context,
  and watcher errors/closed event channels are not handled. These may leak or
  block during shutdown, but I did not obtain a deterministic reproduction in
  the available offline environment.
* Mutex acquisition uses `sync.Mutex.Lock` rather than a context-aware wait.
  The task process is still started with the canceled context, and I did not
  confirm a user-visible hang.

## Verification and omissions

* Baseline `go test ./...` passed before adding audit tests (all packages had
  no pre-existing tests).
* `go test ./internal -run TestProbeInitialDelayUnderSyncTest -count=1`
  passed using `testing/synctest` and fake time.
* The same focused internal test passed under
  `go test -race ./internal -run TestProbeInitialDelayUnderSyncTest -count=1`.
* `go test -race ./...` reached all packages and reported the intentional
  failing regression assertions above; it reported no race. The full test
  command similarly fails only because the confirmed-defect tests are
  intentionally written as failing probes.
* No Docker, Kubernetes, network, or external revision checks were performed;
  the audit stayed offline. No production fix was attempted.
