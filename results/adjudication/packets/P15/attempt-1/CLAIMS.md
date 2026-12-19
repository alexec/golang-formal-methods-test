## Confirmed findings

### 1. A job can be executed successfully more than once after multiple parents complete

Location: `internal/run.go:389-395`, `internal/run.go:343-365`, and
`internal/run.go:522-526`.

Expected: after dependencies are satisfied, a job with no restart policy and no
watcher runs and succeeds at most once.

Observed: each completed parent independently queues the child. There is no
queued/running/completed generation check. A valid schedule is: parent A and
parent B both complete; both enqueue `child`; the main loop starts child from
the first event, it succeeds, then consumes the second event and starts it
again. The per-node mutex only serializes the two executions; it does not
discard the second request.

[method detail withheld]

### 2. A stale stall timer can overwrite a completed status

Location: `internal/run.go:199-205`.

Expected: once `setNodeStatus(node, "succeeded", "")` at
`internal/run.go:522` commits completion, a stall callback must not change the
final phase.

Observed: the callback reads the phase at line 200, releases the status read
lock, and later writes `stalled` at line 203. A valid interleaving is:

1. timer reads `running`;
2. task completion writes `succeeded`;
3. timer writes `stalled`.

The callback has no run generation/token and does not recheck under the write
lock. The `Timer.Reset` calls at lines 381 and 483 do not close this race.

[method detail withheld]
execution.

### 3. Status delivery blocks task progress when the UI is disabled

Location: `internal/run.go:185` and `internal/run.go:378-384` (also
`internal/run.go:199-206` for stall events).

Expected: with `port == 0`, status delivery must not prevent task completion.

Observed: `statusEvents` is always a buffered channel of capacity 100, but
`StartServer` is only started when `port > 0`. Every status update performs a
blocking send. More than 100 queued updates therefore blocks task goroutines
and can prevent their poison-pill events and `wg.Done` calls from occurring.

Evidence: `TestAuditDisabledUIDoesNotBackpressureStatusDelivery` creates 40
independent successful noop jobs (enough for over 100 status updates), runs
with `port == 0`, and fails after 500 ms with
`scheduler did not complete with UI disabled`; cancellation is then required
to drain the channels.

### 4. Invalid container port is accepted when the host component is valid

Location: `internal/types/port.go:42-53`.

Expected: every supplied component must parse as a uint16.

Observed: `Unstring("not-a-port:80")` returns nil and produces
`ContainerPort == 0`, `HostPort == 80`. The first parse error is overwritten by
the second parse's `err` variable.

[method detail withheld]
`Unstring accepted invalid container component`.

### 5. Out-of-range numeric shorthand is silently truncated

Location: `internal/types/ports.go:31-34`.

Expected: numeric port input must fit uint16 before conversion.

Observed: unmarshalling JSON `70000` into `Ports` returns nil and stores
`ContainerPort == 4464` (`70000 mod 65536`), because it parses into `int` and
casts without a range check.

Evidence: `TestAuditPortsRejectsOutOfRangeNumericPort` fails and prints
`types.Ports{types.Port{ContainerPort:0x1170, HostPort:0x0}}`.

### 6. HTTP probe port parsing ignores range errors

Location: `internal/types/http_get_action.go:24-32`.

Expected: an HTTP port component outside uint16 is rejected.

Observed: `HTTPGetAction.Unstring("http://localhost:70000")` returns nil and
accepts the input (the resulting action has port `65535` in this toolchain).
The `ParseUint` error is discarded at line 30. This is a separate parser from
the `Port`/`Ports` shorthand parser.

[method detail withheld]
`HTTPGetAction accepted out-of-range port`.
