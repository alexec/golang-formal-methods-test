# Scheduler and port-parsing audit

Scope: manual, read-only review of the repository in this workspace. No code was
executed, no tests were run, and no production files were changed.

## Confirmed findings

### 1. A dependency fan-in can execute a job more than once

File: `internal/run.go:389-395`, `internal/run.go:343-364`, `internal/run.go:522-527`

Expected: without a watcher or a restart policy, a job that succeeds is started
at most once.

Observed: every successful parent independently sends the child name to
`events`. The child-name handler starts a new goroutine for every such event and
has no completed/already-queued guard. `node.mu` serializes overlapping runs but
does not suppress a later run. A child can therefore run, succeed, and then run
and succeed again.

Concrete schedule: workflow `A`, `B`, and `C`, with `C.dependencies = [A, B]`;
all three are jobs, with no `watch` entries and default restart policy
`Never`. When `A` succeeds it queues `C`; when `B` succeeds it queues `C`
again. If the first `C` event is processed and its run completes before the
second `C` event is processed, both runs succeed. The `queueChildren` calls at
lines 389-395 are the two independent enqueue points; the handler at lines
343-364 does not check the node's terminal state before launching.

### 2. A stall timer can overwrite a completed run

File: `internal/run.go:196-207`

Expected: once a run has published its final status (`succeeded`, `failed`, or
`cancelled`), a stall timer must not change that status.

Observed: the callback reads the phase with `getPhase()` and, in a separate
operation, writes `stalled` with `setStatus()`. There is no lock spanning the
check and write, and there is no final-state check immediately before the
write.

Concrete schedule: with a task in `running` and its stall timer ready, the
timer callback reads `running`; before line 203 executes, the task finishes and
line 522 publishes `succeeded`; the callback then executes line 203 and
publishes `stalled`. The completed status is overwritten. `TaskNode.status`
only makes each individual read/write safe; it does not make this compound
check-and-set atomic.

### 3. Disabling the UI can block workflow progress on status delivery

File: `internal/run.go:185-188`, `internal/run.go:378-384`,
`internal/run.go:218-229`

Expected: with the UI disabled (`port <= 0`), status delivery must not prevent
tasks from completing.

Observed: `statusEvents` is a buffered channel of capacity 100. `StartServer`
is started only when `port > 0`, but task status publication always performs a
blocking send to that channel. In normal operation the only general consumer
is the server broadcaster; the shutdown drain is reached only after context
cancellation.

Concrete schedule: run with `port = 0` and 34 independent, short jobs, each
having no watcher and default `Never` restart policy. Each execution publishes
at least `waiting`, `running`, and `succeeded`, yielding at least 102 status
events. Once the 100-slot buffer fills, a worker blocks in line 383. More
workers can block there, and the affected runs cannot reach their completion
path/poison pill; the main loop has no normal-path consumer for
`statusEvents`, so progress can halt indefinitely.

### 4. Numeric JSON ports outside `uint16` are accepted and wrapped

File: `internal/types/ports.go:31-34`

Expected: successful port parsing requires every supplied port component to
parse as a `uint16`; out-of-range and negative values must be rejected.

Observed: the numeric JSON value is decoded into an `int`, then converted to
`uint16` without a range check. The conversion can wrap and the method returns
nil.

Concrete input: a ports field of `65536` is decoded successfully as `int(65536)`
and appended as `Port{ContainerPort: 0}`. A ports field of `-1` is likewise
accepted and becomes `65535` after conversion. Neither supplied component
successfully parsed as `uint16`, yet unmarshalling reports success.

### 5. URL-based port parsers discard range errors

Files: `internal/types/http_get_action.go:24-33`,
`internal/types/probe.go:63-93`

Expected: a supplied URL port must parse as a `uint16`; an out-of-range port
must make parsing fail.

Observed: both paths call `strconv.ParseUint(..., 16)` and discard its error.
They return success while assigning the conversion result (zero on the error
case).

Concrete inputs: `http://localhost:70000/` passed to
`HTTPGetAction.Unstring`, and `tcp://localhost:70000` passed to `Probe.Unstring`.
The URL parser accepts the numeric authority, `ParseUint` reports a range
error, and the ignored error permits successful parsing with port `0`.

## Hypotheses / non-confirmed observations

None recorded as findings. I did not infer defects from possible goroutine
timing beyond the concrete schedules above; the stall issue is nevertheless a
confirmed race because the check and write are separate synchronization
operations.

## Omissions and review limits

- This was a manual review only, as requested: no compilation, execution,
  tests, race detector, fuzzing, network access, or dependency/source lookup
  was performed.
- I reviewed the scheduler and port/probe parsing paths visible in this
  workspace, but did not audit unrelated process backends, browser behavior,
  filesystem watcher edge cases, or external library implementations.
- No tests or models were added; the report contains the concrete schedules and
  inputs needed to reproduce the findings without changing production files.
- No attempt was made to identify the upstream revision.
