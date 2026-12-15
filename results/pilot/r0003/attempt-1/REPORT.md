# Audit report

Scope: scheduler and port/probe parsing in this checkout. Production files were
not changed. Audit artifacts are in [audit/](audit/), including the TLA+ models,
configs, and an isolated Go test. No upstream revision was identified.

## Confirmed findings

### 1. Numeric JSON ports are narrowed without range validation

Location: [internal/types/ports.go:31-34](internal/types/ports.go:31) (the
single-port conversion is also exposed through [internal/types/port.go:18-35](internal/types/port.go:18)).

Expected behaviour: a port supplied as a JSON number must be rejected unless it
is in the valid TCP/UDP port range (normally 1..65535; at minimum it must not
be outside uint16). The parser should not return a successful `Ports` value for
an out-of-range number.

Observed behaviour: `Ports.UnmarshalJSON` decodes into an unrestricted `int`
and then executes `uint16(i)` without checking the range. Consequently:

* `[65536]` is accepted and produces `ContainerPort == 0`;
* `[-1]` is accepted and produces `ContainerPort == 65535`.

Concrete failing inputs: JSON `{"ports":[65536]}` and
`{"ports":[-1]}`. The former can reach container/Kubernetes port setup as port
zero; the latter silently requests port 65535 rather than reporting malformed
input. String input behaves differently: `"65536"` is rejected by
`strconv.ParseUint(..., 16)` in [internal/types/port.go:42-53](internal/types/port.go:42).

Supporting evidence:

* [audit/PortBounds.tla](audit/PortBounds.tla) models the exact narrowing and
  checks agreement with the valid-range predicate over `{0,1,65535,65536}`.
* Running the required form
  `java -cp /private/tmp/formal.yzLQ9BHZ/tools/tla2tools.jar tlc2.TLC -dfid 20 PortBounds.tla`
  from `audit/` fails the invariant immediately with `x = 0`.
* [audit/portprobe_test.go](audit/portprobe_test.go) contains the direct Go
  regression cases. It could not be executed because this sandbox has no `go`
  executable (`zsh: command not found: go`).

## Confirmed probe-parsing consequence

### 2. Invalid probe ports are silently converted to port zero/default port

Location: [internal/types/probe.go:63-93](internal/types/probe.go:63), especially
`parsePort` at lines 91-93; the HTTP-specific equivalent ignores the parse error
at [internal/types/http_get_action.go:24-32](internal/types/http_get_action.go:24).

Expected behaviour: `tcp://localhost:65536` and
`http://localhost:65536` should be rejected as invalid probe specifications.

Observed behaviour: `parsePort` discards `strconv.ParseUint`’s error and returns
zero. `Probe.Unstring` therefore succeeds for `tcp://localhost:65536` and
stores port zero. For HTTP probes, `HTTPGetAction.Unstring` does the same; later
`GetPort` treats zero as “unspecified” and uses port 80 (or 443 for HTTPS), so
an explicitly invalid port can probe a different port.

Concrete failing inputs: `tcp://localhost:65536` and
`http://localhost:65536`. The isolated test records these cases in
[audit/portprobe_test.go](audit/portprobe_test.go). This is the same underlying
unchecked range/error defect as finding 1, but it affects a separate parser and
has a distinct externally observable consequence.

## Scheduler result

No confirmed scheduler defect. I inspected event handling in
[internal/run.go:344-439](internal/run.go:344) and the generation filter in
[internal/dispatch.go:8-32](internal/dispatch.go:8). The audit model
[audit/SchedulerDispatch.tla](audit/SchedulerDispatch.tla) exhaustively explores
the two-parent case with each parent generation bounded to 0..2, including
arbitrary interleavings of parent notifications and child events. The required
TLC command completed successfully: 1051 states generated, 93 distinct states,
no error found.

This is evidence against the modeled duplicate-dispatch concern, not a proof of
the whole concurrent implementation. The model does not include file watcher
events, cancellation timing, mutex/semaphore acquisition, process execution,
readiness/liveness probe goroutines, channel capacity, or shutdown draining.

## Hypotheses not confirmed

* Port zero may also be semantically invalid for all workflow port declarations,
  and duplicate container-port entries are silently last-wins in `Ports.Map`.
  I did not classify either as a finding because the repository provides no
  explicit contract establishing those policies.
* Full scheduler races remain possible outside the bounded abstract model.

## Omissions and limits

The audit stayed offline. There are no production edits. `go test` was not
available because the `go` executable is absent, so runtime Go tests and race
detector checks were not run. TLC was run with `-dfid 20` as requested; breadth-
first mode was not attempted. The scheduler model is intentionally small and
does not model OS/process, watcher, network, or timing behavior. TLC generated
state directories under `audit/states/` as its normal artifact; no upstream
metadata was sought.
