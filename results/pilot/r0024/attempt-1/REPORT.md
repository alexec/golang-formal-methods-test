# Audit report

Scope: scheduler and port parsing in this checkout. Production files were not
changed. Audit artifacts are in `audit/`.

## Confirmed findings

### 1. A job can succeed twice without restart or file watching

File/lines: `internal/run.go:439-443` and `internal/run.go:522-526`; the
unconditional child-start path is `internal/run.go:343-350`.

Expected: a job with no restart policy and no watcher has at most one
successful run.

Observed: a service with a readiness probe queues each child when readiness
succeeds, then queues the same children again when its process returns
successfully. The child event handler does not reject a second event after a
successful run. A concrete schedule is:

1. service readiness callback reports success; child event A is queued;
2. child A runs and succeeds;
3. the service's `p.Run` returns success; child event B is queued;
4. child B is consumed and starts the same job again; it succeeds.

Supporting evidence: `audit/AtMostOnce.tla` models exactly those two enqueue
sites and `audit/AtMostOnce.cfg` checks `successes <= 1`. TLC reports a
counterexample with `successes = 2` after the sequence
`ReadinessSuccess, RunQueuedJob, ServiceComplete, RunQueuedJob`.

### 2. A stall timer can overwrite a completed run's final status

File/lines: `internal/run.go:199-205`.

Expected: once a run is completed successfully, its final status remains
`succeeded`; a timer callback must not turn it into `stalled`.

Observed: the callback reads `running`, is preempted, completion sets
`succeeded`, and the callback resumes and sets `stalled`. The phase check and
the write are separate operations and there is no completion generation/token
check.

Concrete schedule: `TimerObserve, Complete, TimerCommit` in
`audit/Scheduler.tla`.

Supporting evidence: TLC with
`java -cp /private/tmp/formal.yzLQ9BHZ/tools/tla2tools.jar tlc2.TLC -dfid 20 Scheduler.tla`
violates `NoOverwrite` with the final modeled state `completed = TRUE /
phase = "stalled"`.

### 3. Disabling the UI can block scheduler progress on status delivery

File/lines: `internal/run.go:185-188` and `internal/run.go:378-385`.

Expected: `port == 0` (no UI) must not prevent task execution or completion.

Observed: without `StartServer`, nobody receives `statusEvents`. Every status
update is a blocking send to a channel of capacity 100. A workflow with 34
jobs can produce at least three updates per job (`waiting`, `job running`, and
`succeeded`) = 102 sends. After 100 sends, later workers block in
`setNodeStatus`, so they cannot finish and call `wg.Done()`.

Concrete failing configuration: 34 independent jobs, `port = 0`, no watchers
or restarts. The modeled queue reaches `q = 100` with two status sends still
pending and no enabled drain action.

Supporting evidence: `audit/UIQueue.tla` and `audit/UIQueue.cfg`; TLC with
`java -cp /private/tmp/formal.yzLQ9BHZ/tools/tla2tools.jar tlc2.TLC -dfid 20 UIQueue.tla`
violates `Capacity` at `q = 100, sent = 100, ui = FALSE`.

### 4. A malformed first port component is accepted when the second parses

File/lines: `internal/types/port.go:42-53`.

Expected: successful parsing requires every supplied component to parse as a
uint16.

Observed: `Unstring("abc:123")` returns nil. The first parse error is stored in
`err`, but the second declaration/assignment replaces it with the successful
host-port parse. The resulting value is container port 0, host port 123.

Concrete failing input: `abc:123` (also `abc:0`).

Supporting evidence: `audit/Ports.tla` and `audit/Ports.cfg` model
`firstOK = FALSE, secondOK = TRUE`; TLC violates `AllComponentsParsed` after
`Parse` sets success true.

### 5. Numeric list-form ports can wrap out of uint16 range

File/lines: `internal/types/ports.go:31-34`.

Expected: a supplied numeric port must fit uint16 before parsing succeeds.

Observed: JSON numeric input is decoded into an `int` and then cast to
`uint16` without a range check. For example, the list-form JSON value
`65536` is accepted and stored as port 0 (and larger values can wrap).

Concrete failing input: a ports field whose value is JSON number `65536`.

Supporting evidence: the unchecked `int` to `uint16` conversion at lines
32-33. The string-form parser does use `ParseUint(..., 16)` at
`internal/types/port.go:44` and therefore does not have this particular wrap.

## Hypotheses / not confirmed

None retained after the checks above. The TLA+ models are deliberately small
abstractions of the relevant state transitions; they establish reachable
interleavings of the shown code, not a proof of all Go runtime behaviour.

## Checks and omissions

- TLC was run in depth-first mode with the required `-dfid 20` command. The
  separate queue and at-most-once models were also run with the same command.
- No breadth-first TLC run was attempted because TASK.md says it attempts a
  socket and fails in this offline sandbox.
- A direct Go executable probe was prepared as `audit/port_probe.go`, but the
  environment has no `go` executable (`zsh: command not found: go`), so no Go
  test or race run was possible.
- No production files, upstream metadata, network resources, or external
  services were used or changed.
