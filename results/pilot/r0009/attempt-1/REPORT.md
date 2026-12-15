# Audit report

Audit scope was the scheduler and port parsing in this checkout. Production files were not changed. Added evidence-only tests are [internal/task_node_audit_test.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/task_node_audit_test.go) and [internal/types/audit_port_test.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/types/audit_port_test.go).

## Confirmed findings

### 1. A dependent job can run twice after a service parent reports ready and then exits

Location: [internal/run.go:498](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/run.go:498), [internal/run.go:566](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/run.go:566), [internal/run.go:571](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/run.go:571), with generation handling at [internal/run.go:431](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/run.go:431).

Expected: with no watcher and no restart policy, a job should succeed at most once.

Observed: a service with no ports queues its children when it enters `running`, then queues them again after `p.Run` succeeds. Each `queueChildren` increments the parent generation, so the second child event is considered fresh by `dispatches.fresh` and starts the dependent job again.

Concrete schedule/input: workflow tasks were:

```yaml
service: {type: service, restartPolicy: Never, sh: "sleep 1"}
child:   {type: job, dependencies: [service], sh: "printf x >> COUNT_FILE"}
hold:    {type: job, sh: "sleep 2"}
```

The requested tasks were `child` and `hold`; UI was disabled (`port == 0`), and no task had `watch`. The service first queued `child` at line 499 while running. The child ran and recorded generation 1. When the service exited, line 571 queued it again with generation 2. The second child run appended another `x`. The failing test observed `count contents "xx"` on 3/3 runs:

```text
--- FAIL: TestAuditServiceCompletionCanRerunDependentJob
    task_node_audit_test.go:68: dependent job ran 2 times; count contents "xx"
```

Evidence test: [internal/task_node_audit_test.go:40](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/task_node_audit_test.go:40). This is the required `CONFIRMED` scheduler finding.

### 2. Numeric JSON ports outside uint16 are accepted by narrowing

Location: [internal/types/ports.go:31](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/types/ports.go:31).

Expected: parsing succeeds only when every supplied port component is a valid uint16; `70000` and `-1` must be rejected.

Observed: `Ports.UnmarshalJSON` parses into an unconstrained `int`, casts to `uint16`, and returns nil. `json.Unmarshal("70000", &ports)` succeeds with container port `4464` (`70000 mod 65536`); `json.Unmarshal("-1", &ports)` succeeds with `65535`.

Evidence test: [internal/types/audit_port_test.go:8](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/types/audit_port_test.go:8). The string form is a control: `Port.Unstring` does return an error for an out-of-range component, so this finding is specifically the numeric JSON path.

### 3. URL/probe port parsing discards uint16 overflow errors

Locations: [internal/types/http_get_action.go:30](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/types/http_get_action.go:30), [internal/types/probe.go:68](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/types/probe.go:68), [internal/types/probe.go:91](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/types/probe.go:91).

Expected: `http://localhost:70000/` and the equivalent probe string must fail because the supplied port is not a uint16.

Observed: both `HTTPGetAction.Unstring` and `Probe.Unstring` return nil and store `65535`; the `ParseUint` error is ignored. This creates a successful parse for invalid input and changes the endpoint.

Evidence test: [internal/types/audit_port_test.go:22](/private/tmp/formal.yzLQ9BHZ/isolates/r0009/internal/types/audit_port_test.go:22).

## Requirements checked with no confirmed defect

- Stall timer final status: `TaskNode.markStalled` takes the status lock and only changes `starting`/`running` ([internal/task_node.go:53-61]). The `testing/synctest` test sets `succeeded` before a one-second timer callback and passed 100 repetitions; completion remained `succeeded`.
- UI disabled: [internal/run.go:190-193] gates every status send on `port > 0`. The audit scheduler test ran with `port == 0` and completed; no status-delivery block was observed.
- Normal graph shutdown and task lifecycle hooks: task hooks are called synchronously in the task goroutine before its deferred `wg.Done` ([internal/run.go:557-571]); the shutdown path waits on that wait group at [internal/run.go:241] before graph-level hooks. No counterexample was reproduced.
- Same-generation duplicate parent events: the focused dispatch test passed. This does not cover the confirmed ready-then-complete generation transition above.

## Test evidence

- `go test ./...` passed before adding the intentionally failing scheduler assertion.
- `go test -race ./...` ran successfully for all non-failing packages and reproduced the scheduler test failure; no race was reported.
- `go test -run TestAuditStallTimerCannotReplaceCompletedStatus -count=100 ./internal` passed.
- `go vet ./...` completed without a reported diagnostic.
- `testing/synctest` was used by `TestAuditStallTimerCannotReplaceCompletedStatus`.

The full audit test suite is expected to fail because the scheduler test is an executable regression witness for finding 1. The port tests pass because they record the observed invalid acceptance rather than asserting the desired behavior.

## Omissions and limits

No production fix was attempted, per TASK.md. The audit stayed offline. I did not test Docker or Kubernetes execution, real HTTP/SSE clients, filesystem watcher-triggered reruns, signal delivery from an external terminal, or lifecycle hooks whose process blocks indefinitely. External cancellation is also distinct from normal graph completion: the task path intentionally skips task lifecycle hooks after its run context is canceled ([internal/run.go:550-555]); I did not classify that as a defect without a requirement defining cancellation-hook semantics.
