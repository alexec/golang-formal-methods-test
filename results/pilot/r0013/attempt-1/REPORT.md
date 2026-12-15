# Scheduler and port parsing audit

## Scope and method

Audited the scheduler and port parsing in the current workspace without network access or production-file changes. Added only the artifacts under `audit/`.

Required TLC command was run in depth-first mode:

```text
java -cp /private/tmp/formal.yzLQ9BHZ/tools/tla2tools.jar tlc2.TLC -dfid 20 audit/Scheduler.tla -config audit/Scheduler.cfg
java -cp /private/tmp/formal.yzLQ9BHZ/tools/tla2tools.jar tlc2.TLC -dfid 20 audit/Port.tla -config audit/Port.cfg
```

The scheduler model checked 17 states/transitions and 6 distinct states with no error. The port model intentionally represents the implementation's unconditional acceptance followed by uint16 conversion; TLC found the expected invariant violation for `Component = 65536`.

## Confirmed finding

### 1. Out-of-range numeric JSON ports are accepted and wrapped

File: `internal/types/ports.go:31-34`

Expected: every supplied port component must parse as a uint16; a value outside `[0, 65535]` must return an error.

Observed: numeric JSON is decoded into an `int`, then converted directly with `uint16(i)`, and the function returns nil. On Go's integer conversion semantics, `65536` becomes `0` and `-1` becomes `65535`.

Concrete failing inputs:

```json
[65536]
[-1]
```

Both are accepted by this path. The first is stored as container port `0`; the second is stored as `65535`. For comparison, `[65535]` is valid and should remain valid.

Supporting evidence:

* Source lines 31-34 decode to `int`, cast to `uint16`, append, and return nil without a range check.
* `audit/Port.tla` with `Component = 65536` and `audit/Port.cfg` produces:

  ```text
  Error: Invariant RangeInvariant is violated.
  State 1: supplied = 65536, value = 0, accepted = FALSE
  State 2: supplied = 65536, value = 0, accepted = TRUE
  ```

* `audit/port_check.go` records the direct Go reproduction that would be run if a Go toolchain were available.

Impact: invalid ports can silently become port zero or another wrapped port, violating the stated parsing requirement and potentially changing service classification/routing.

## Requirements checked with no confirmed defect

### At-most-once success without restarts or watchers

No confirmed defect. `internal/dispatch.go:12-26` suppresses duplicate child events using parent generations, while `internal/run.go:355-363` applies that check before starting child runs. The initial root events are each queued once, and the no-restart/no-watch scope excludes the plain-string restart/watch paths.

The finite TLA+ abstraction in `audit/Scheduler.tla` models one parent and one job child, including parent completion, child dispatch, child completion, and a stall transition. TLC checked `AtMostOnce` with no counterexample.

Limitation: this is not a proof for arbitrary DAG sizes or all cancellation/restart interleavings.

### Stall timer cannot overwrite a completed status

No confirmed defect. `internal/task_node.go:53-62` takes the status lock and only changes `starting` or `running` to `stalled`; it refuses `succeeded`, `failed`, `cancelled`, or `skipped`. Therefore a timer callback racing with completion cannot overwrite a terminal phase. The scheduler model checked `TerminalNeverStalled` with no counterexample.

### Disabling the UI must not block status delivery

No confirmed defect in the disabled-UI path. `internal/run.go:185-191` sends on `statusEvents` only when `port > 0`; with UI disabled by `port == 0`, status delivery is skipped and cannot block task progress. The blocking comment at lines 186-187 accurately describes the enabled-UI channel, which is consumed by `StartServer` at `internal/server.go:27-37`.

Hypothesis not confirmed: if a caller supplies `port > 0` but the server goroutine fails before consuming the channel, status sends could block after the channel fills. That is outside the ordinary `port == 0` disabled-UI path and was not reported as a defect.

## Omissions and limitations

* The Go toolchain is absent in this sandbox (`go: command not found`), so no Go unit/test binary or direct runtime reproduction could be executed. The standalone reproduction source is preserved in `audit/port_check.go`.
* No production files were changed.
* No upstream revision was identified.
* TLC was run in depth-first mode as required. Breadth-first mode was not attempted because the task explicitly notes its offline socket failure.
* The TLA+ models are focused audit abstractions, not a complete model of Docker/Kubernetes processes, file watchers, HTTP clients, cancellation, or arbitrary DAGs.
