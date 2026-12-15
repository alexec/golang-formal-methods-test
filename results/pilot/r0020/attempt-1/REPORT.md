# Scheduler and port-parsing audit

## Scope and method

Manual source review only, performed offline. No code, tests, binaries, or
external sources were executed or changed. The reviewed paths were the
scheduler and run lifecycle in `internal/run.go`, task state synchronization in
`internal/task_node.go`, dispatch de-duplication in `internal/dispatch.go`, UI
status delivery in `internal/server.go`, and port decoding in
`internal/types/port.go` and `internal/types/ports.go`.

## Confirmed findings

### 1. Numeric `ports` values outside uint16 are silently narrowed

- **Location:** `internal/types/ports.go:31-34`
- **Expected:** A port is accepted only when every supplied component parses as
  an unsigned 16-bit integer. Values below 0 or above 65535 must make parsing
  fail.
- **Observed:** The scalar JSON form is decoded into an `int`, then converted
  directly to `uint16`. The conversion is unchecked and can wrap/truncate.
- **Concrete failing input:**

  ```json
  {"ports": 65536}
  ```

  `json.Unmarshal` into `int` succeeds, the conversion stores container port
  `0`, and `Ports.UnmarshalJSON` returns `nil`. Likewise, `{"ports": -1}` is
  accepted and stores `65535`.
- **Supporting evidence:** Lines 31-34 use `var i int`, `json.Unmarshal(data,
  &i)`, and `uint16(i)`; unlike `Port.Unstring` at
  `internal/types/port.go:44` and `:54`, there is no `strconv.ParseUint(...,
  16)` and no range/error check.

## Requirement review with no confirmed defect

- **At most one success for a job without restarts/watchers:** No confirmed
  counterexample found. Root scheduling is one event per DAG node
  (`internal/run.go:94-99`), and child events are filtered by parent
  generations (`internal/run.go:365-369`, `internal/dispatch.go:12-26`). The
  default job restart policy is `Never` (`internal/types/task.go:129-137`).

- **Stall timer cannot overwrite a completed run's final status:** No confirmed
  counterexample found. `markStalled` takes the same status lock used by
  `setStatus` and only changes `starting` or `running`
  (`internal/task_node.go:43-62`). A completed `succeeded` or `failed` phase is
  therefore rejected by the timer callback (`internal/run.go:208-214`).

- **UI disabled does not block status delivery:** No confirmed counterexample
  found. `sendStatus` sends only when `port > 0`
  (`internal/run.go:188-195`), so the no-UI path does not send to the
  otherwise UI-owned `statusEvents` channel. With a UI enabled, the server's
  broadcaster uses non-blocking per-client sends (`internal/server.go:27-37`).

- **Normal shutdown lets task lifecycle hooks finish:** No confirmed
  counterexample found. Task hooks run synchronously in the task goroutine
  (`internal/run.go:551-568`), whose `WaitGroup` completion is deferred until
  the goroutine returns (`internal/run.go:393-395`). Shutdown waits for that
  group before running the graph hook (`internal/run.go:227-265`), and hooks
  use an independent signal-derived context (`internal/run.go:584-598`).

## Hypotheses / non-findings requiring runtime or broader specification

The shared per-node stall timer is reset by every run and is not tagged with a
run generation (`internal/run.go:206-215`, `:414-417`, `:520-522`). A timer
callback already queued while one run ends could therefore affect a subsequent
run. This is a plausible cross-run race, but it does not overwrite the prior
completed run's final phase, and the task requirements do not define whether a
restart/watch transition must isolate stale timer callbacks. It is recorded as
a hypothesis, not a confirmed finding.

## Omissions

No tests or separate models were added because the task requested manual review
and the confirmed defect is directly established by the decoding code. No
execution, fuzzing, race detection, dependency inspection, network access, or
upstream/revision identification was attempted. This report does not assess
processor implementations, watcher error-channel handling, or HTTP endpoint
behavior except where needed to evaluate the listed requirements.
