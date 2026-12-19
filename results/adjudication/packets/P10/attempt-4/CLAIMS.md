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
[method detail withheld]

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

[method detail withheld]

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
[method detail withheld]
that helper and logs `localhost:0`. Concrete workflow input:

```json
{"tasks":{"web":{"type":"service","ports":{"containerPort":8080}}}}
```

The parsed value has `ContainerPort=8080`, `HostPort=0`, and
`GetHostPort()=8080`; the line in `run.go` formats the raw field, so the
running-task announcement is `http://localhost:0`.
