## Confirmed findings

### 1. A dependent job can run twice after a service parent reports ready and then exits

Location: [internal/run.go:498](internal/run.go:498), [internal/run.go:566](internal/run.go:566), [internal/run.go:571](internal/run.go:571), with generation handling at [internal/run.go:431](internal/run.go:431).

Expected: with no watcher and no restart policy, a job should succeed at most once.

Observed: a service with no ports queues its children when it enters `running`, then queues them again after `p.Run` succeeds. Each `queueChildren` increments the parent generation, so the second child event is considered fresh by `dispatches.fresh` and starts the dependent job again.

Concrete schedule/input: workflow tasks were:

```yaml
service: {type: service, restartPolicy: Never, sh: "sleep 1"}
child:   {type: job, dependencies: [service], sh: "printf x >> COUNT_FILE"}
hold:    {type: job, sh: "sleep 2"}
```

[method detail withheld]

```text
--- FAIL: TestAuditServiceCompletionCanRerunDependentJob
[method detail withheld]
```

[method detail withheld]

### 2. Numeric JSON ports outside uint16 are accepted by narrowing

Location: [internal/types/ports.go:31](internal/types/ports.go:31).

Expected: parsing succeeds only when every supplied port component is a valid uint16; `70000` and `-1` must be rejected.

Observed: `Ports.UnmarshalJSON` parses into an unconstrained `int`, casts to `uint16`, and returns nil. `json.Unmarshal("70000", &ports)` succeeds with container port `4464` (`70000 mod 65536`); `json.Unmarshal("-1", &ports)` succeeds with `65535`.

[method detail withheld]

### 3. URL/probe port parsing discards uint16 overflow errors

Locations: [internal/types/http_get_action.go:30](internal/types/http_get_action.go:30), [internal/types/probe.go:68](internal/types/probe.go:68), [internal/types/probe.go:91](internal/types/probe.go:91).

Expected: `http://localhost:70000/` and the equivalent probe string must fail because the supplied port is not a uint16.

Observed: both `HTTPGetAction.Unstring` and `Probe.Unstring` return nil and store `65535`; the `ParseUint` error is ignored. This creates a successful parse for invalid input and changes the endpoint.

[method detail withheld]
