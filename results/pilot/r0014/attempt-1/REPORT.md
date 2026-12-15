# Manual audit report

Scope: read-only manual review of the Go scheduler and port parsing, against the
requirements in `TASK.md`. No code was executed, no tests were run, and no
production files were changed. Line numbers below refer to the reviewed tree.

## Confirmed findings

### 1. Normal completion can cancel a task's success lifecycle hook

Location: `internal/run.go:420-427`, `internal/run.go:566-571`, and
`internal/run.go:300-324`.

Expected behaviour: normal workflow shutdown must allow a task lifecycle hook
to run to completion before the task context is cancelled and before the
workflow returns.

Observed behaviour: `setNodeStatus` sets `succeeded`, sends a poison pill, and
returns. The main loop can consume that poison pill, see that all requested
tasks are complete, and call the workflow `cancel()` before the task goroutine
reaches `runLifecycleHook`. The hook is then called with the already-cancelled
run context at line 567. A real process hook using `exec.CommandContext` can be
terminated immediately, so it is not guaranteed to finish.

Concrete schedule: one requested job with no dependencies, `restartPolicy:
Never`, and `lifecycle.onSuccess` naming a command task whose command sleeps
for 10 seconds. The job succeeds; its success status queues the poison pill;
the main loop cancels the graph; only then does the job goroutine invoke the
success hook with the cancelled context.

Supporting evidence: line 426 sends the completion event before line 567 calls
the hook; lines 319-324 cancel on completion; line 594 passes the received
context directly to `p.Run`; and `internal/proc/host.go:35` binds that context
to `exec.CommandContext`.

### 2. Numeric JSON port values are narrowed without uint16 validation

Location: `internal/types/ports.go:31-34`.

Expected behaviour: successful port parsing requires every supplied component
to parse as a uint16; values outside 0..65535, including negative values, must
be rejected.

Observed behaviour: the numeric JSON form is first decoded into an `int`, then
converted to `uint16` without checking range. Invalid values therefore wrap
and return success.

Concrete failing inputs: a ports field of `70000` is accepted as container
port `4464` (`70000 mod 65536`); a ports field of `-1` is accepted as `65535`.

Supporting evidence: line 32 decodes into `int`, line 33 performs the unchecked
`uint16(i)` conversion, and line 34 returns nil. By contrast, the string form
uses `strconv.ParseUint(..., 16)` in `internal/types/port.go:44-52`.

### 3. Probe URL port parse errors are discarded

Location: `internal/types/probe.go:63-76` and `internal/types/probe.go:91-94`.

Expected behaviour: an explicitly supplied probe port must parse as a uint16;
an invalid or out-of-range port must make probe parsing fail.

Observed behaviour: `parsePort` ignores the error from `strconv.ParseUint` and
returns the zero value. `Probe.Unstring` then constructs a TCP or HTTP probe
and returns only the earlier `url.Parse` error. For URL forms accepted by
`url.Parse` with a port component, the invalid component is silently changed
to port 0 and parsing succeeds.

Concrete failing input: `tcp://localhost:65536` reaches `parsePort("65536")`,
which cannot parse as uint16, but the discarded error produces port 0 and
`Probe.Unstring` returns nil. The same defect applies to a non-numeric port
component such as `tcp://localhost:abc` when accepted by the URL parser.

Supporting evidence: line 68 calls `parsePort` and lines 69-76 use the result
without an error; lines 91-93 explicitly assign `_` to the `ParseUint` error.

## Requirement checks with no additional confirmed finding

- **At most one successful job run without restart/watch:** the reviewed
  dispatch path records parent generations and suppresses duplicate
  `childEvent`s (`internal/dispatch.go:12-31`); no confirmed violation was
  established for a job with no watcher and no restart request.
- **Stall timer cannot overwrite a completed status:** `markStalled` takes the
  status lock and only changes `starting` or `running`
  (`internal/task_node.go:50-63`), so it does not overwrite `succeeded`,
  `failed`, `cancelled`, or `skipped` in the reviewed path.
- **UI disabled must not block status delivery:** `sendStatus` sends only when
  `port > 0` (`internal/run.go:187-194`), so the no-UI (`port == 0`) path does
  not send to `statusEvents`.

## Hypotheses not promoted to findings

None. Potential timer-reset and event-ordering concerns were checked against
the status lock and the generation filter but did not have enough evidence for
a separate confirmed defect under the stated scenarios.

## Omissions and method

This was manual code review only, as required. I did not execute the program,
compile it, run tests, inspect runtime behavior, access the network, identify
an upstream revision, or add tests/models. I reviewed the scheduler, task
status/timer code, UI status path, lifecycle execution path, and port/probe
parsing code visible in this workspace. External process implementations and
unrelated workflow features were not exhaustively audited.
