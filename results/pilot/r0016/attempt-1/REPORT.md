# Scheduler and port-parsing audit

Scope: manual, read-only review of the Go sources in this workspace. No code,
tests, binaries, network access, or upstream comparison was used. Findings
below are based on source-level control-flow and data-flow analysis only.

## Confirmed findings

### 1. Invalid probe ports are silently converted to port zero

Files/lines: `internal/types/probe.go:63-88,91-94` and
`internal/types/http_get_action.go:24-33`.

Expected behavior: parsing a probe URL with a non-numeric or out-of-range port
must return an error, so invalid configuration cannot silently probe a
different endpoint.

Observed behavior: both parsers call `strconv.ParseUint(..., 16)` and discard
the error. `parsePort` returns `uint16(0)` on failure; `HTTPGetAction.Unstring`
also returns `nil` regardless of the port parse result.

Concrete failing inputs:

* `Probe.UnmarshalJSON([]byte("\"tcp://localhost:99999\""))` produces a TCP
  probe with port 0 and no error (99999 is outside uint16).
* `HTTPGetAction.Unstring("http://localhost:not-a-port")` produces port 0 and
  returns nil (assuming the URL parser accepts the URL form; the discarded
  parse result is independently sufficient for an out-of-range port such as
  `99999`).

Supporting evidence: `probe.go:68` uses `parsePort(u.Port())`, while
`probe.go:91-94` ignores `ParseUint`'s error. `http_get_action.go:30-33`
does the same and returns nil at line 33. A later probe formats the resulting
zero port into `localhost:0` (`internal/probe.go:27` and
`internal/probe.go:40`/`HTTPGetAction.GetURL`), rather than rejecting the
configuration.

### 2. Readiness failure is overwritten as cancellation, so the task does not
fail or restart normally

Files/lines: `internal/run.go:481-490,550-555`.

Expected behavior: when a readiness probe reaches its failure threshold, the
task should retain a failed state (and follow its configured restart/failure
propagation policy), or the implementation should explicitly document
cancellation as the intended terminal state.

Observed behavior: the readiness callback first calls
`setNodeStatus(node, "failed", ...)` and then calls `cancel()`. When the
process returns, the common post-`Run` path checks `errors.Is(ctx.Err(),
context.Canceled)` and immediately calls `setNodeStatus(node, "cancelled", "")`
and returns. It therefore skips the `err != nil` branch, including the
restart-policy handling and failure hook.

Concrete failing schedule: run a service with a readiness probe that cannot
connect, for example a task with `type: Service`, command `sleep 100`, and
`readinessProbe: "tcp://localhost:65534?failureThreshold=1"`. After the
failure callback, the node transitions `starting -> failed -> cancelled`.
Its child remains blocked because `phase.Blocked` treats `cancelled` as
blocking (`internal/verified/phase/phase.go:8-16`), and an `Always` service is
not restarted by the cancellation branch.

Supporting evidence: the failure callback and cancellation are adjacent in
`run.go:487-489`; the cancellation check precedes the error/restart branch at
`run.go:550-563`. The blocking rule explicitly sends all non-running,
non-succeeded, non-skipped phases—including `cancelled`—to `true`.

### 3. Default host ports are printed as zero in scheduler status output

File/lines: `internal/run.go:329-334`, especially line 333.

Expected behavior: a port written in the normal shorthand form, such as
`ports: ["8080"]`, should be reported to the user as host port 8080.

Observed behavior: the status output prints the raw `Port.HostPort` field.
The parser intentionally leaves `HostPort` zero for the shorthand form only
when the scalar is represented as a `Port` object through other construction
paths; `GetHostPort` is the canonical defaulting method. Thus a task whose
in-memory port is `Port{ContainerPort: 8080, HostPort: 0}` is announced as
`http://localhost:0`, even though the Docker binding and task APIs use
`GetHostPort()` and resolve it to 8080.

Concrete failing input: a task containing an object port
`{"containerPort":8080}` (or a programmatically constructed equivalent),
which unmarshals to `HostPort == 0`. When it reaches `running`, the scheduler
logs `http://localhost:0` at line 333; `internal/types/port.go:66-73` says the
effective host port is 8080.

Supporting evidence: `internal/proc/container.go:232-235` uses
`p.GetHostPort()`, and `Task.GetHostPorts` does too (`task.go:97-102`), while
the scheduler alone uses `port.HostPort` directly.

### 4. Numeric port values above 65535 are truncated in the scalar port form

File/lines: `internal/types/ports.go:31-34`.

Expected behavior: a numeric port outside the uint16 range must be rejected.

Observed behavior: the scalar JSON value is decoded into an `int`, then cast
to `uint16` without a range check.

Concrete failing input: `ports: 70000` is accepted and stored as container
port 4464 (`70000 mod 65536`), rather than returning an error. This differs
from the string/object paths, whose `ParseUint`/typed JSON decoding reject
out-of-range values.

Supporting evidence: line 32 only checks whether decoding to `int` succeeded;
line 33 performs the narrowing conversion. No validation follows it.

## Hypotheses / lower-confidence observations

* `internal/types/ports.go:20-29` appends decoded ports to the existing slice
  instead of replacing it. If the same `Ports` value is unmarshaled more than
  once, old entries survive. This is likely a custom-unmarshal state-reuse
  defect, but ordinary workflow loading may never reuse a value, so it is not
  classified as a confirmed workflow failure here.
* `Ports.Less` (`internal/types/ports.go:12-14`) sorts raw `HostPort` values,
  so defaulted ports with `HostPort == 0` sort before explicit ports rather
  than by effective host port. No call to `sort.Sort` was found in the reviewed
  sources, so impact is currently unconfirmed.

## Omissions and review limits

I did not execute the program, run tests, compile, access the network, inspect
external dependencies, or infer/identify an upstream revision. There are no
existing tests in the reviewed workspace that establish the intended port
grammar or readiness-failure contract. I therefore did not claim findings
requiring runtime timing, Docker/Kubernetes behavior, or undocumented CLI
compatibility. The audit focused on scheduler state transitions, dependency
dispatch, custom port/probe parsing, and their direct consumers.
