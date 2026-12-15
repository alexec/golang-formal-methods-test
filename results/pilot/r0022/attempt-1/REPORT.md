# Manual audit report

Scope: scheduler and port parsing only. This is a manual source review. I did not
execute the program, run tests, use network access, inspect an upstream revision,
or modify production files. `TASK.md` did not authorize any additional evidence
artifacts, so this directory contains only this report.

## Confirmed findings

### 1. Numeric port JSON silently wraps outside the `uint16` range

- Location: `internal/types/ports.go:31-34`.
- Expected: a port outside 0..65535 (including a negative port) should be
  rejected, as the string parser does with `strconv.ParseUint(..., 16)` and as
  `Port.UnmarshalJSON` does for object fields.
- Observed: the numeric branch unmarshals into `int`, converts directly to
  `uint16`, and returns nil. `65536` becomes 0; `-1` becomes 65535.
- Failing input: `{"ports":65536}` is accepted with
  `ContainerPort == 0`; `{"ports":-1}` is accepted with
  `ContainerPort == 65535`.
- Evidence: lines 31-34 contain no range check, while lines 41-43 route string
  values through `Port.Unstring`, whose `ParseUint` is range checked.
- Impact: invalid workflow configuration can bind/probe an unintended port or
  be interpreted as an automatically/defaulted port.

### 2. Reusing a `Ports` value accumulates old entries

- Location: `internal/types/ports.go:20-29` and `:40-45`.
- Expected: decoding a new JSON value into a field replaces the prior slice,
  matching normal `encoding/json` slice behavior.
- Observed: both the array and string-list branches append to `*p` without
  clearing it.
- Failing input sequence: decode `["80"]` into a `Ports`, then decode
  `["81"]` into the same value. The result is two entries, 80 and 81, rather
  than only 81. The same issue occurs when a workflow/task object is decoded
  repeatedly into an existing value.
- Evidence: every successful element is appended at lines 26-28 or 40-45 and
  there is no reset before parsing.
- Impact: stale port bindings and probes can survive configuration reloads or
  reuse of a decoded object.

### 3. Probe port parsing accepts a missing port as port zero

- Location: `internal/types/probe.go:63-75` and `:91-94`.
- Expected: a TCP probe must contain a valid port; a missing port should be a
  parse error rather than a probe aimed at port zero.
- Observed: `Unstring` calls `parsePort` and discards its parse error. An empty
  URL port parses to zero and the method still returns the URL parse result
  (nil).
- Failing input: `"tcp://localhost"` is accepted as a TCP probe with
  `TCPSocket.Port == 0`; `probeLoop` subsequently dials `localhost:0`.
- Evidence: `parsePort` ignores `strconv.ParseUint`'s error at line 92, and
  `Unstring` assigns its result without validation at line 68.
- Impact: malformed readiness/liveness configuration is accepted and can make
  a task fail or wait for an endpoint that can never be the intended service.

### 4. A skipped task with `restartPolicy: Always` prevents scheduler exit

- Location: `internal/run.go:399-403` and `:282-298`.
- Expected: a task explicitly skipped (or skipped by `Task.Skip`) is terminal
  and must not be restarted, regardless of its configured restart policy.
- Observed: the skip path sets phase `skipped` and queues children. The poison
  pill accounting recognizes it as complete, but removes it from
  `pendingTasks` only when restart policy is not `Always`.
- Failing schedule: request task `A`, with `restartPolicy: Always` and
  `tasksToSkip == ["A"]` (equivalently, give A existing targets newer than its
  watched sources so `A.Skip()` is true). A becomes `skipped`; at lines 293-298
  it is removed from `remainingTasks` but remains in `pendingTasks`. No future
  event can make it running, so `len(pendingTasks)` never reaches zero and the
  run does not terminate.
- Evidence: lines 285-286 mark `skipped` complete, but line 295 gates removal
  on `GetRestartPolicy() != "Always"`.

### 5. Explicit readiness is bypassed for a service with no ports

- Location: `internal/run.go:429-448` and `:451-457`.
- Expected: when `ReadinessProbe` is configured, dependents should be queued
  only after that probe succeeds, including for a service that exposes no
  ports.
- Observed: the probe goroutine is started, but the service branch checks only
  `t.Ports != nil`. With no ports it immediately sets `running` and calls
  `queueChildren`, independent of readiness.
- Failing schedule: service A has `type: Service`, no `ports`, and a failing
  `readinessProbe`; job B depends on A. B is queued immediately while A is not
  ready (and may later be marked failed).
- Evidence: readiness success also queues children at lines 439-443, but the
  no-port branch queues them unconditionally at lines 455-457.

### 6. Probe failure is overwritten by cancellation, preventing terminal handling

- Location: `internal/run.go:429-447` and `:507-512`.
- Expected: a failed liveness/readiness probe should leave the task failed so
  the configured restart policy and dependent-task blocking logic can handle
  it. The task comments say liveness failures restart the task.
- Observed: either callback first sets phase `failed` and calls the task
  context's `cancel`. When `p.Run` returns, the common cancellation check sees
  `ctx.Err() == context.Canceled`, overwrites the phase with `cancelled`, and
  returns before the normal failed/restart path.
- Failing schedule: a host-backed service with a readiness or liveness probe
  whose first check fails. The callback executes lines 432-434 or 444-446;
  `exec.CommandContext` returns after cancellation; lines 509-512 set
  `cancelled`. The poison-pill accounting has no terminal case for
  `cancelled`, so a requested task can remain outstanding indefinitely and no
  restart is scheduled.
- Evidence: the failure status and cancellation are adjacent in the callbacks,
  and the cancellation branch precedes the `err != nil` restart branch at
  lines 509-517.

### 7. Default host ports are displayed as port zero

- Location: `internal/run.go:311-315`.
- Expected: shorthand `"8080"` and an explicit `HostPort: 0` (which the type
  documents as defaulting to the container port) should be reported as
  `localhost:8080`.
- Observed: runtime Docker binding uses `GetHostPort()` at
  `internal/proc/container.go:232-234`, but the scheduler's status output uses
  the raw `port.HostPort` field.
- Failing input: a running service with `ports: ["8080"]` is logged as
  `http://localhost:0`; its actual binding is host port 8080.
- Evidence: the defaulting rule is implemented at
  `internal/types/port.go:66-72`, while the output bypasses it at
  `internal/run.go:314`.

### 8. Duplicate dependency entries enqueue a task repeatedly

- Location: `internal/run.go:53-60`, `internal/dag.go:31-34`, and
  `internal/run.go:389-395`.
- Expected: listing the same dependency twice should not change execution; a
  task should run once per scheduling event/restart policy.
- Observed: each dependency occurrence creates an edge, and each duplicate
  child appears in `Children`. When the parent completes, `queueChildren` sends
  the child once per duplicate edge.
- Failing schedule: A has `dependencies: []`; B has
  `dependencies: ["A", "A"]`, and both are requested. A completion queues B
  twice. The first B goroutine is cancelled by the second event at
  `internal/run.go:343-360`, causing an unnecessary cancellation/re-execution
  and potentially different side effects for a non-idempotent job.
- Evidence: `AddEdge` appends without deduplication and `queueChildren` emits
  every stored child; no validation rejects duplicate dependencies.

### 9. An explicitly empty port list changes service scheduling

- Location: `internal/run.go:451-457` and `internal/types/task.go:106-114`.
- Expected: omitted ports and `ports: []` both mean that no ports are exposed;
  a service without an explicit readiness probe should be treated consistently.
- Observed: `GetReadinessProbe` uses `len(t.Ports)`, but scheduler startup uses
  the nilness test `t.Ports != nil`. An empty-but-non-nil list therefore takes
  the `starting` path rather than the no-port `running` path.
- Failing schedule: service A has `type: Service`, `ports: []`, no explicit
  readiness probe, and a long-running process; B depends on A. A is marked
  `starting` and no readiness probe exists to transition it to `running`, so B
  is never queued. With the `ports` field omitted, A is marked running and B
  is queued immediately.
- Evidence: `GetReadinessProbe` returns nil when the length is zero (lines
  110-114), while line 452 tests only `!= nil`.

## Hypotheses / not confirmed

None recorded. I excluded issues that would require runtime behavior, version
assumptions, or an unstated workflow-language contract to establish.

## Omissions and review limits

I did not execute code, compile, run tests, inspect generated documentation, or
exercise Docker/Kubernetes/network behavior. I did not add tests or models,
because the task supplied no separate evidence allowance and requested a
manual-only audit. Findings are based on the cited source paths and the stated
input/schedule traces.
