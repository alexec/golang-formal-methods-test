# Workflow engine audit

## Scope and method

Audited the scheduler in `internal/run.go`, `internal/dispatch.go`, `internal/task_node.go`, and `internal/verified/phase/phase.go`, plus port parsing in `internal/types/port.go`, `ports.go`, `probe.go`, and `http_get_action.go`.

I added only separate audit artifacts under `tla/`; no production files were changed. TLC was run in depth-first mode with `-dfid 20`, using the supplied TLA+ JAR. The shell did not provide `go` or `rg`; therefore Go tests and a compiled runtime reproducer could not be run. The scheduler result below is for the finite abstraction in `tla/Scheduler.tla`, not a proof of all implementation behavior.

## Confirmed findings

### 1. Numeric port-list values are accepted outside the uint16 port range

- Location: `internal/types/ports.go:31-34`.
- Expected: a port value must be rejected unless it is a valid port number (1 through 65535; at minimum it must fit the `uint16` representation). An out-of-range JSON value must not silently become another port.
- Observed: the numeric branch unmarshals into an unrestricted Go `int`, casts it to `uint16`, and returns nil. The conversion wraps modulo 65536.
- Failing input: `{"ports": [65536]}`. The resulting port is `ContainerPort == 0`, with no unmarshal error. `{"ports": [65537]}` becomes `ContainerPort == 1`. `{"ports": [0]}` is also accepted.
- Supporting evidence: `tla/PortParsing.tla` models the same acceptance and conversion boundary. TLC run with `tla/PortParsing.cfg` and `-dfid 20` reports `The invariant of NoOutOfRangeAccepted is equal to FALSE` at the initial state. The tested finite input set is `{0, 1, 65535, 65536}`.

### 2. Probe URI port parsing ignores range/parse errors

- Location: `internal/types/probe.go:68-70, 91-94`.
- Expected: an invalid or out-of-range URI port must produce an error, rather than selecting a different endpoint.
- Observed: `parsePort` discards `strconv.ParseUint`'s error and returns the truncated `uint16` value. `Probe.Unstring` then returns the earlier `url.Parse` error value, which is nil for a URI with a numerically oversized port.
- Failing input: `"tcp://localhost:65536"`. `Probe.UnmarshalJSON`/`Unstring` accepts it and creates a TCP probe for port `65535`, not port `65536` and not an error. The same issue applies to an HTTP probe URI.
- Supporting evidence: direct source evaluation of `strconv.ParseUint(s, 10, 16)` followed by `uint16(port)` gives the same wrap behavior as finding 1; the unchecked error is visible at the cited lines. No Go runtime test was possible because `go` is unavailable in the sandbox.

### 3. HTTP action URI parsing likewise ignores port errors

- Location: `internal/types/http_get_action.go:24-32`.
- Expected: `HTTPGetAction.Unstring` must reject a port that cannot be represented as a valid `uint16` port.
- Observed: it ignores the `ParseUint` error and returns nil after storing the converted value.
- Failing input: `"http://localhost:65536/health"`. It is accepted with `Port == 65535`; an oversized port is silently redirected to a different endpoint.
- Supporting evidence: same unchecked `ParseUint(..., 16)` conversion at the cited lines. This is a separate parsing entry point from `Probe.Unstring`.

## Scheduler result

No confirmed scheduler defect was found in the modeled behavior. `tla/Scheduler.tla` abstracts a diamond dependency (`A,B -> C`), arbitrary event delivery order, parent generation increments, and the `fresh`/`record` deduplication logic. TLC completed with no error: 205 states generated, 18 distinct states found. The model includes stuttering and bounds each parent to one generation.

This result does not exclude bugs involving real process/probe callbacks, cancellation, filesystem watchers, semaphores, or timing; those were not modeled.

## Hypotheses / unconfirmed concerns

- The scheduler has substantial concurrent behavior (watchers, timers, process callbacks, cancellation, and buffered channels) that was not exhaustively modeled. No specific counterexample was promoted to a finding.
- Port zero may be semantically invalid for this engine, but the repository does not state that contract explicitly; it is reported as part of the range issue only where the value is clearly out of the usable port range.

## Artifacts and omissions

- `tla/PortParsing.tla`, `tla/PortParsing.cfg`, and `tla/PortParsing.tlc.out`.
- `tla/Scheduler.tla`, `tla/Scheduler.cfg`, and `tla/Scheduler.tlc.out`.
- TLC was invoked with the supplied classpath and `-dfid 20`; the environment's `java` command was absent, so its explicit JDK path was used. Breadth-first mode was not attempted, per task instructions.
- `go test ./...` was attempted and could not start because `go` is not installed. No network access, upstream lookup, production edit, or revision identification was attempted.
