# Audit report

Date: 2026-12-15. Scope: scheduler and port parsing in the files present in this
workspace. Production files were not modified.

## Confirmed findings

### 1. Two-component port strings can accept an invalid container port

File: [internal/types/port.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0017/internal/types/port.go:42)

Expected: every supplied component of `container:host` must parse as a base-10
uint16, otherwise `Unstring` must return an error.

Observed: `Unstring("bad:80")` returns nil and stores `ContainerPort == 0` and
`HostPort == 80`. Line 44 stores the first parse error in `err`, but line 51
uses `:=` to replace that error with the host parse result; line 53 then returns
the successful host result. `Unstring("80:bad")` does return an error.

Concrete failing input: `bad:80`.

Evidence: `audit/Ports.tla` abstracts these exact two parses. TLC produced:

```
State 1: input = "bad:80", accepted = FALSE, container = 0, host = 0
State 2: input = "bad:80", accepted = TRUE,  container = 0, host = 80
Error: Invariant EveryComponentValid is violated.
```

### 2. Numeric JSON ports are narrowed without uint16 validation

File: [internal/types/ports.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0017/internal/types/ports.go:31)

Expected: a numeric supplied port is accepted only when it is in uint16 range.

Observed: JSON is decoded into an unrestricted Go `int`, then cast to uint16
without checking range. `{"ports": [65536]}` (or the equivalent direct
`Ports` JSON) is accepted and becomes port 0; `[ -1 ]` is accepted and becomes
65535.

Concrete failing inputs: `[65536]` and `[-1]`.

### 3. HTTP and generic probe port parsing silently converts invalid ports to 0

Files: [internal/types/http_get_action.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0017/internal/types/http_get_action.go:24)
and [internal/types/probe.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0017/internal/types/probe.go:91).

Expected: a supplied port that is not a uint16 must make parsing fail.

Observed: `HTTPGetAction.Unstring` discards the `ParseUint` error at line 30
and returns nil. `parsePort` does the same at lines 92-93. For example,
`HTTPGetAction.Unstring("http://localhost:99999/")` returns nil with port 0;
the corresponding probe form also silently produces port 0.

Concrete failing inputs: `http://localhost:99999/` and a probe string with
port `99999` (for example `tcp://localhost:99999`).

## Scheduler requirement checks

No confirmed defect was found for the stall-status or UI-disabled requirements.
`TaskNode.markStalled` takes the status lock and only changes `starting` or
`running` ([internal/task_node.go:53](/private/tmp/formal.yzLQ9BHZ/isolates/r0017/internal/task_node.go:53)); it therefore does not directly change `succeeded` or another completed phase. `sendStatus` is a no-op when `port <= 0`
([internal/run.go:187](/private/tmp/formal.yzLQ9BHZ/isolates/r0017/internal/run.go:187)), so UI status delivery is not required in that mode.

Normal workflow success/failure hooks are called synchronously after the
wait-group drain and with a background signal context
([internal/run.go:241](/private/tmp/formal.yzLQ9BHZ/isolates/r0017/internal/run.go:241),
[internal/run.go:264](/private/tmp/formal.yzLQ9BHZ/isolates/r0017/internal/run.go:264)); no defect was confirmed for the stated normal-shutdown requirement.

## Hypothesis requiring caller-contract clarification

If duplicate root task names are valid input, the at-most-once requirement has
a scheduler defect. `RunSubgraph` enqueues every entry in `taskNames` without
deduplication ([internal/run.go:93](/private/tmp/formal.yzLQ9BHZ/isolates/r0017/internal/run.go:93)), and root string events bypass the child-event freshness check. With `taskNames == []string{"job", "job"}`, schedule the first run to finish successfully before the main loop handles the second root event; the second event starts the same job again, yielding two successes despite no watcher or restart. If the caller guarantees unique task names, this is only a hypothesis and is not counted as confirmed.

## Models and test artifacts

- `audit/Ports.tla` and `audit/Ports.cfg`: minimal TLC counterexample for the
  mixed string parser.
- `audit/Scheduler.tla` and `audit/Scheduler.cfg`: small state model covering
  run count, completion, stall, UI-disabled state, and hook state. The model's
  deliberately unconstrained `TimerAfterFinish` action produces the expected
  `FinalStatusStable` counterexample; source inspection shows the corresponding
  implementation guard in `markStalled`, so this is a race-condition check,
  not a source finding.
- `audit/port_test.go`: isolated regression tests for invalid string and HTTP
  port inputs.

TLC was run offline with:

```
java -cp /private/tmp/formal.yzLQ9BHZ/tools/tla2tools.jar tlc2.TLC -dfid 20 -config Scheduler.cfg Scheduler
java -cp /private/tmp/formal.yzLQ9BHZ/tools/tla2tools.jar tlc2.TLC -dfid 20 -config Ports.cfg Ports
```

The required depth-first mode was used; no breadth-first run or network access
was attempted. TLC found the intentional scheduler timer counterexample and the
port counterexample above. The Go toolchain (`go`) is not installed in this
sandbox, so `go test ./audit` could not be run. No upstream revision was sought.
