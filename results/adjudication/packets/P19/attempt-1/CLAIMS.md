## Confirmed findings

### 1. Invalid container side can be accepted in a `container:host` port

Location: `internal/types/port.go:44-53`.

Expected: `bad:123` must be rejected because its container-port component is
not a decimal uint16.

Observed: `Unstring` saves the first parse error in `err`, then declares a new
`err` in the host-port initializer (`hostPort, err := ...`). The return at line
53 returns the host parse result, losing the container parse error. Thus
`bad:123` returns nil and produces `{ContainerPort: 0, HostPort: 123}`.

Concrete evidence:

[method detail withheld]
    Unstring("bad:123") => main.port{container:0x0, host:0x7b}, err=<nil>

[method detail withheld]
production function, used because compiling the whole module would require an
[method detail withheld]
the initial state (`input = "Bad"`, `valid = TRUE`).

### 2. Out-of-range scalar numeric ports wrap instead of being rejected

Location: `internal/types/ports.go:31-34`.

Expected: the scalar JSON port `65536` is invalid for a uint16 port and must
return an error.

Observed: it is decoded into an unconstrained `int`, cast to `uint16`, and
accepted as port 0. The same issue applies to negative values on platforms
where `int` accepts them: the conversion wraps before validation.

Concrete evidence:

    Ports JSON 65536 => cast=0, err=<nil>

[method detail withheld]

### 3. Numeric ports inside a JSON array are rejected although scalar numeric
ports are accepted

Location: `internal/types/ports.go:20-29`, together with
`internal/types/port.go:18-35`.

Expected: if the scalar form `ports: 8080` is supported, the natural list form
`ports: [8080]` should also decode, or the accepted syntax should be
documented and enforced consistently.

Observed: array decoding uses `[]Port`; each numeric element invokes
`Port.UnmarshalJSON`, which attempts to decode the number as a string and
returns a JSON type error. The scalar path separately accepts an `int`.

Concrete failing input: `{"ports":[8080]}` (or the equivalent workflow
fragment) fails during JSON unmarshalling, while `{"ports":8080}` succeeds.
This is established directly by the mutually exclusive array/scalar branches
and the `Port` string-only fallback; no network or external input was used.

### 4. Default host ports are displayed as port 0

Location: `internal/run.go:310-315`.

Expected: for a port specified in a form that leaves `HostPort == 0` (for
example scalar JSON `ports: 8080` at `internal/types/ports.go:32-34`), the
displayed URL should use the effective host port 8080, consistent with
`Port.GetHostPort` and the actual container/probe paths.

Observed: the scheduler log reads `port.HostPort` directly and prints
`http://localhost:0`; `GetHostPort` is not used. The effective port elsewhere
is 8080 because `GetHostPort` defaults zero to `ContainerPort`.

Concrete input: a running service task with `ports: 8080`. The “all requested
tasks are running” progress output prints port 0 even though the effective
host port is 8080.

### 5. A service with an explicit readiness probe but no ports releases
dependents before readiness

Location: `internal/run.go:429-448,451-457`.

Expected: an explicit readiness probe gates dependent tasks regardless of
whether the service exposes ports.

Observed: the service branch queues children immediately when `t.Ports == nil`
and does not check whether an explicit readiness probe exists. A dependent can
therefore run while the service is still `starting` and its readiness probe
has not succeeded.

Concrete schedule: service `svc` has no `ports`, has a readiness probe that has
not returned success, and job `job` depends on `svc`. `svc` enters
`starting`; the no-port branch calls `queueChildren`; `job` is scheduled before
the probe callback can set `svc` to `running`.

[method detail withheld]

    State 1: Parent = starting, Child = pending, ready = FALSE
    State 2: Parent = starting, Child = running,  ready = FALSE
[method detail withheld]
