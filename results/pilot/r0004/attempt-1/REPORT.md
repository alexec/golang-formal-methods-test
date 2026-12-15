# Scheduler and port parsing audit

Scope: the checked-out workspace only. Production files were not modified.
The separate artifacts are in [audit](audit), including the TLA+ model, TLC
configuration/output, and a Go observation test.

## Confirmed findings

### 1. A job with multiple parents can run successfully twice

File/lines: [internal/run.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0004/internal/run.go:361), [internal/run.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0004/internal/run.go:365), [internal/run.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0004/internal/run.go:369); the predicate is implemented in [internal/dispatch.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0004/internal/dispatch.go:16).

Expected: without a restart or watcher, a job should succeed at most once.

Observed: for `A -> C` and `B -> C`, process B's child event before A completes.
At C's first event, `parentGens` is `{A:0,B:1}` and is recorded. After A
completes, C receives another child event; `parentGens` is `{A:1,B:1}`. The
`fresh` loop sees `A:1 > seen[A]:0` and starts C again. This is a successful
double dispatch, not a restart or watcher event.

Supporting evidence: `audit/SchedulerAudit.tla` models the event-processing
interleaving and TLC reports `NoDuplicateJob` violated with `runs=2`. The exact
required TLC command and trace are recorded in `audit/TLC-output.txt`.

## Confirmed port parsing defect

### 2. Numeric port shorthand accepts values outside uint16

File/lines: [internal/types/ports.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0004/internal/types/ports.go:31).

Expected: successful port parsing requires every supplied component to parse as
uint16; `65536` and `-1` must be rejected.

Observed: numeric shorthand is first decoded into `int`, then converted to
`uint16` without range validation at lines 32--34. Thus JSON `65536` is accepted
and stored as container port `0` (and a negative value is likewise converted).
This can cause an invalid input to be treated as a valid port specification.

Supporting artifact: `audit/port_audit_test.go` records the executable
observation (`65536` returns no error and produces port 0). The Go toolchain is
not installed in this sandbox (`go: command not found`), so that test could not
be executed here; the conclusion follows directly from the standard `int` to
`uint16` conversion in the cited code.

## Requirements checked with no defect found

- Stall status: [internal/task_node.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0004/internal/task_node.go:53) takes the same status lock for the phase check and write, and only changes `starting`/`running` to `stalled`. A completed phase cannot be overwritten by `markStalled`.
- UI disabled: [internal/run.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0004/internal/run.go:191) sends status only when `port > 0`; with the UI disabled, status delivery does not block on `statusEvents`.
- Normal shutdown hooks: [internal/run.go](/private/tmp/formal.yzLQ9BHZ/isolates/r0004/internal/run.go:229) waits for task goroutines, whose task hooks run before `wg.Done`, and invokes the graph hook synchronously after the wait at line 265.

## Omissions and limits

- No upstream revision was identified.
- No production source or production test file was changed.
- Go tests/builds could not run because `go` is unavailable. The required TLC
  command ran offline in depth-first mode and found the scheduler violation;
  no breadth-first TLC run was attempted because the task explicitly notes its
  socket failure in this sandbox.
- This audit did not exercise Docker/Kubernetes runtime behavior, OS signal
  delivery, or live HTTP clients.
