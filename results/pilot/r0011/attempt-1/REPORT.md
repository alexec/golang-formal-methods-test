# Scheduler and port-parsing audit

Scope: manual, offline review of the Go sources in this directory. No code,
tests, binaries, network calls, or upstream-revision lookup were used. No
production files were changed. The line numbers below refer to the reviewed
working tree.

## Confirmed findings

### F1 — Numeric port syntax silently wraps out-of-range values

**Location:** `internal/types/ports.go:31-34`.

**Expected behaviour:** A numeric JSON port must either represent a valid
`uint16` port or be rejected. The string syntax in
`internal/types/port.go:42-56` already rejects values outside `0..65535` via
`strconv.ParseUint(..., 16)`.

**Observed behaviour:** The numeric-list path decodes into an `int`, then
casts to `uint16` without checking range. This accepts invalid values after
modulo-65536 conversion.

**Concrete failing inputs:**

```json
{"ports": [70000]}
```

produces a port whose container port is `4464` (`70000 - 65536`), and

```json
{"ports": [-1]}
```

produces `65535`. Equivalent string values such as `"70000"` and `"-1"`
are rejected by `Port.Unstring`.

**Supporting evidence:** `Ports.UnmarshalJSON` uses
`json.Unmarshal(data, &i)` followed by `Port{ContainerPort: uint16(i)}`;
there is no bounds check. The resulting wrapped value is subsequently used
by `Ports.Map` (`internal/types/ports.go:59-64`), Docker bindings, probes,
and Kubernetes forwarding.

### F2 — A documented lowercase job type does not block dependents while running

**Location:** `internal/task_node.go:128-130`, with the task-type values in
`internal/types/task_type.go:3-7`.

**Expected behaviour:** For the documented `type: job`, a dependent must wait
until the parent succeeds (or is skipped). A running job is blocking, as
specified by `internal/verified/phase/phase.go:4-16`.

**Observed behaviour:** `Task.GetType` returns an explicitly supplied type
unchanged (`internal/types/task.go:202-209`). The task documentation says the
values are lowercase `service` or `job` (`internal/types/task.go:37-40`), but
the constants are uppercase `Job` and `Service`. Thus `type: job` is not equal
to `types.TaskTypeJob`; `TaskNode.blocked` passes `isJob == false` to
`phase.Blocked`, which treats a running task as non-blocking.

**Concrete failing schedule:**

```yaml
tasks:
  build:
    type: job
    command: ["long-running-command"]
  publish:
    dependencies: [build]
    command: ["publish"]
```

When `build` reaches `running`, the queued `publish` event sees
`phase.Blocked("running", false) == false` and starts `publish` before
`build` succeeds. The same mismatch also causes default restart-policy and
completion comparisons that test `TaskTypeService` to miss lowercase
`service`.

**Supporting evidence:** The scheduler uses the same case-sensitive service
comparison at `internal/run.go:297` and `internal/run.go:482`.

### F3 — Service readiness is bypassed when the service has no ports

**Location:** `internal/run.go:460-480` and `internal/run.go:482-487`.

**Expected behaviour:** A service with an explicit readiness probe should
queue dependents only after the readiness callback reports success,
regardless of whether the service exposes a port.

**Observed behaviour:** `Task.GetType` classifies a task with a readiness
probe as a service (`internal/types/task.go:202-209`). For a service with
`Ports == nil`, the scheduler nevertheless executes the `else` branch at
`internal/run.go:485-487`, marks it `running`, and calls `queueChildren`
immediately. The readiness loop is started earlier, but its result does not
gate dependents. A service with non-nil ports takes the `starting` branch and
is gated by the readiness callback instead.

**Concrete failing schedule:**

```yaml
tasks:
  api:
    type: Service
    readinessProbe: "http://localhost:8080/health"
    command: ["start-api"]
  client:
    dependencies: [api]
    command: ["use-api"]
```

With no `ports` field, `api` immediately queues `client` at the initial
status transition, before `/health` succeeds.

**Supporting evidence:** `GetReadinessProbe` supports an explicit probe
without ports (`internal/types/task.go:103-113`), while the branch that
decides whether to wait tests only `t.Ports != nil`.

### F4 — Re-decoding ports appends instead of replacing the existing value

**Location:** `internal/types/ports.go:20-29` and `internal/types/ports.go:36-46`.

**Expected behaviour:** JSON unmarshalling into an existing slice field should
replace the field with the value represented by the new JSON document.

**Observed behaviour:** Both the array and string-list paths append to `*p`
without clearing it. Reusing a workflow object or unmarshalling a new value
into an existing `Ports` variable retains stale ports and can create duplicate
bindings or map entries.

**Concrete failing input:** Starting with `p = Ports{{ContainerPort: 80}}`,
unmarshal `["8080"]`. The resulting value contains both `80` and `8080`,
rather than only `8080`. Repeating the same decode accumulates another
`8080`.

**Supporting evidence:** The append loops are the only assignments to `*p`
in both branches; unlike ordinary slice unmarshalling, no temporary result is
assigned back after successful decoding.

### F5 — Default host ports are printed as port zero in the scheduler status

**Location:** `internal/run.go:317-323`.

**Expected behaviour:** For a port declaration such as `"8080"`, the
effective host port is 8080, because `Port.GetHostPort` explicitly defaults a
zero `HostPort` to `ContainerPort` (`internal/types/port.go:69-75`). Status
output should report the same effective endpoint used by Docker and probes.

**Observed behaviour:** The status logger prints the raw `port.HostPort`
field. For the declaration `ports: ["8080"]`, that field remains zero after
parsing, so the status says `http://localhost:0` even though the effective
binding and readiness probe use 8080.

**Concrete failing input:**

```yaml
tasks:
  web:
    ports: ["8080"]
```

When the task is reported as running, the printed endpoint uses `:0`.

**Supporting evidence:** Docker uses `p.GetHostPort()` at
`internal/proc/container.go:232-235`, and automatic readiness uses it at
`internal/types/task.go:110-112`; only the status path reads `HostPort`
directly.

## Hypotheses / non-confirmed concerns

None retained as findings. During review I considered timer closure capture,
multi-parent dispatch generation, duplicate container-port declarations, and
probe cancellation timing. The available source was insufficient to establish
an additional defect without executing or relying on external/runtime
behaviour, so these are omitted rather than reported as confirmed.

## Omissions and review limits

- No execution, compilation, tests, race detector, fuzzing, Docker/Kubernetes
  interaction, or network access was performed, per task instructions.
- No test or model artifact was added; the report contains concrete manual
  counterexamples instead.
- External schema/documentation beyond comments and code in this directory was
  not consulted.
- The upstream revision was not investigated.
