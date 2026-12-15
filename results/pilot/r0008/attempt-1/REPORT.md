# Workflow engine scheduler and port parsing audit

Date: 2026-12-15

Production files were not modified. The evidence tests are in
[`audit_tests/audit_test.go`](audit_tests/audit_test.go) and the deterministic
concurrency smoke test is in [`audit_tests/synctest_test.go`](audit_tests/synctest_test.go).

## Confirmed findings

### 1. Numeric port input silently wraps instead of rejecting out-of-range values

Location: [`internal/types/ports.go:31-34`](internal/types/ports.go:31), in the
numeric `Ports.UnmarshalJSON` path.

Expected: a port number outside the `uint16` range, or a negative port, is
rejected with an error.

Observed: the code decodes into an `int` and casts without checking the range.
The concrete inputs `70000`, `-1`, and `null` were accepted as follows:

```text
70000 -> ContainerPort 0x1170, GetHostPort() 4464
-1    -> ContainerPort 0xffff, GetHostPort() 65535
null  -> one Port{ContainerPort: 0, HostPort: 0}
```

The first two are incorrect narrowing/wrapping. The `null` result is also an
invalid zero-port entry rather than a type error. The observations come from
`TestPortNumericRangeObserved`, run with `go test -v ./audit_tests`.

### 2. Reusing a `Ports` value across JSON unmarshalling appends stale ports

Location: [`internal/types/ports.go:20-29`](internal/types/ports.go:20) and
[`internal/types/ports.go:40-45`](internal/types/ports.go:40).

Expected: unmarshalling a new JSON array into a slice-valued field replaces the
previous contents, as ordinary `encoding/json` slice unmarshalling does.

Observed: the custom unmarshaler appends to `*p` and never clears it. The
concrete sequence `["80"]`, then `["443"]`, produced two ports:

```text
[{ContainerPort:80 HostPort:80}, {ContainerPort:443 HostPort:443}]
```

Evidence: `TestPortUnmarshalAppendsObserved` in the audit tests.

### 3. An explicitly empty `ports` list prevents a service from releasing dependents

Location: [`internal/run.go:489-494`](internal/run.go:489).

Expected: a service with no ports should be marked running and release
dependents immediately; this is the adjacent `t.Ports == nil` behavior and is
also the documented meaning of a service without ports in
[`internal/types/task.go:37-40`](internal/types/task.go:37).

Observed: `ports: []` is non-nil, so the scheduler sets the service to
`starting`. With no readiness probe (because the list is empty), it never
queues children while the service is running. A concrete schedule was:

```text
svc:    type=service, ports=[], command=["sleep","1"]
child:  command=["true"], dependencies=["svc"]
run:    requested task=child, context timeout=200ms
```

At timeout, the evidence log showed `svc (starting)` and `child (pending)`;
`logs/child.log` did not exist. The run returned `failed tasks: [svc]` after
the test cancellation killed the intentionally long-running service. This is
from `TestEmptyPortsServiceDoesNotReleaseChildObserved`. The defect is the
nil-versus-empty test, not the expected cancellation result of the harness.

### 4. Scheduler status output prints zero for default host ports

Location: [`internal/run.go:324-327`](internal/run.go:324), specifically the
use of `port.HostPort` at line 327.

Expected: a port specified as a container-only port is displayed using its
effective host port, `port.GetHostPort()`.

Observed: object and numeric JSON forms can leave `HostPort == 0`; the
effective-port helper then returns `ContainerPort`, but the scheduler bypasses
that helper and logs `localhost:0`. Concrete workflow input:

```json
{"tasks":{"web":{"type":"service","ports":{"containerPort":8080}}}}
```

The parsed value has `ContainerPort=8080`, `HostPort=0`, and
`GetHostPort()=8080`; the line in `run.go` formats the raw field, so the
running-task announcement is `http://localhost:0`.

## Hypotheses not promoted to findings

- `StartServer` calls `wg.Add(1)` inside the goroutine that is launched by
  `RunSubgraph`, while shutdown can call `wg.Wait()`. This is a plausible
  early-cancellation `WaitGroup` ordering hazard, but it was not confirmed by
  a reproducible failure or race report within the budget.
- The direct `data[0]` indexing in the custom JSON unmarshalers may panic for a
  caller that invokes them with an empty byte slice. Normal `encoding/json`
  decoding did not provide that input in the exercised cases, so this remains
  unconfirmed and is omitted from the findings.

## Verification and omissions

Executed offline:

```text
go test ./...
go test -v ./audit_tests
go test -race ./...
```

All completed successfully after the evidence tests were made observational
(the scheduler test intentionally records the cancellation result rather than
asserting it is successful). `testing/synctest` was used in
`TestSynctestTimerAndCompletion`; it passed and advances a fake one-second
timer deterministically.

There were no pre-existing tests. No production code, module files, or
upstream metadata were changed or sought. The audit did not exercise Docker,
Kubernetes port forwarding, the HTTP UI over a live listener, filesystem
watcher event storms, signal handling, or every possible malformed JSON token.
