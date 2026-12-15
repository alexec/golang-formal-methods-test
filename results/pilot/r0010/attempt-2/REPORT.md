# Audit report

Scope: scheduler and port parsing in the checked-out workspace. Production
files were not changed. The separate artifacts are under `audit/`.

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

    /private/tmp/formal.yzLQ9BHZ/tools/go/bin/go run ./audit/port_probe.go
    Unstring("bad:123") => main.port{container:0x0, host:0x7b}, err=<nil>

`audit/port_probe.go` is a standalone executable transcription of the
production function, used because compiling the whole module would require an
uncached dependency and the sandbox is offline. `audit/PortParsing.tla` and
its config model this case; TLC reports `ParserMatchesExpected` violated in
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

This output is from the standalone probe. The abstract TLC model contains the
same observed cast and reports its expected-validity invariant violated for
`Overflow` as well (the model stops at the first counterexample, `Bad`).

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

Supporting TLC evidence is in `audit/SchedulerReadiness.tla` and
`audit/SchedulerReadiness.cfg`. With the requested command, TLC produced:

    State 1: Parent = starting, Child = pending, ready = FALSE
    State 2: Parent = starting, Child = running,  ready = FALSE
    Invariant ChildWaitsForReady is violated.

## Hypotheses / not confirmed

None retained. I did not count possible goroutine/timer races as defects
without a reproducible schedule or a model tied to the exact Go semantics.

## Verification and omissions

- TLC was run offline with `java -cp /private/tmp/formal.yzLQ9BHZ/tools/tla2tools.jar tlc2.TLC -dfid 20 ...` for both models. The scheduler model and parser model each found the intended counterexample. Breadth-first mode was not used, per the task instruction.
- The first TLC attempts had only invocation/model syntax errors (relative
  config path and symbolic constants); the corrected runs are the evidence
  reported above.
- The full Go module test/build was not run: the available Go tool attempted
  to download uncached `k8s.io/apimachinery` and offline DNS blocked it.
- No upstream revision was investigated. No production source was modified.
- This audit did not validate Docker/Kubernetes runtime port allocation,
  duplicate-port policy, or probe network behavior beyond the scheduler
  control flow shown above.
