# Manual audit report

Scope: scheduler/run dispatch, stall status handling, UI status delivery, and
port parsing. Review was manual and read-only; no commands that execute the
program, tests, builds, network access, or upstream-history lookup were used.
No production files were changed. No separate test/model artifact was added.

## Confirmed findings

### 1. Numeric port input is narrowed without uint16 validation

- Location: `internal/types/ports.go:31-34`.
- Expected: successful parsing requires the supplied numeric component to be a
  valid uint16, i.e. in `0..65535`.
- Observed: the numeric JSON form is decoded into an `int`, then converted to
  `uint16`; no range check is performed.
- Failing inputs: a `ports` value of `65536` returns success and stores
  `ContainerPort == 0`; `-1` returns success and stores `ContainerPort ==
  65535`.
- Evidence: lines 32-34 return `nil` after `uint16(i)`. In contrast, the
  string form delegates to `Port.Unstring`, which calls `strconv.ParseUint`
  with bit size 16.

### 2. Probe port parsing discards parse errors

- Location: `internal/types/probe.go:91-94`, used by
  `internal/types/probe.go:63-88`.
- Expected: a probe string with a supplied port succeeds only when that port
  parses as uint16; malformed and out-of-range ports must return an error.
- Observed: `parsePort` ignores the `ParseUint` error and returns the narrowed
  value. `Probe.Unstring` returns the URL parse error (`err` from
  `url.Parse`), not a port parse error.
- Failing input: `tcp://localhost:65536` produces a probe with port `0` and
  `Unstring` returns success (assuming the URL itself parses). A nonnumeric
  supplied port has the same error-swallowing path.
- Evidence: line 92 binds the parse error to `_`; line 93 converts the result;
  line 88 returns the unrelated URL parse result.

### 3. HTTP action port parsing discards parse errors

- Location: `internal/types/http_get_action.go:24-33`.
- Expected: an explicitly supplied HTTP URL port must parse as uint16, and a
  parse failure must be returned to the caller.
- Observed: `strconv.ParseUint(x.Port(), 10, 16)` is assigned to `port, _`,
  and the function returns `nil` regardless of that parse error.
- Failing input: `http://localhost:65536/path` yields `Port == 0` and a nil
  `Unstring` error (assuming the URL itself parses).
- Evidence: line 30 discards the conversion error; lines 31-33 store the
  narrowed value and return nil.

## Scheduler requirement checks

No confirmed defect was found for these requirements in the reviewed code:

- Without restarts/watchers, root tasks receive one initial event at
  `internal/run.go:91-95`; child events are deduplicated by parent generation
  at `internal/run.go:355-363` and `internal/dispatch.go:16-26`.
- A stall callback calls `TaskNode.markStalled`, which checks for `starting` or
  `running` while holding the status lock (`internal/task_node.go:53-62`). It
  therefore does not replace `succeeded`, `failed`, `cancelled`, or `skipped`.
- Status delivery is gated by `port > 0` at `internal/run.go:188-192`, so a
  disabled UI does not send to the UI-only channel.

## Hypotheses / non-findings

- Timer callbacks and status updates are concurrent, and a timer from an older
  run can race with a later run's reset. This may produce a stale `stalled`
  indication for a currently running replacement, but the locked phase check
  does not establish a violation of the stated requirement that a completed
  run's final status not be overwritten. It is not reported as a confirmed
  defect.
- Probe callbacks can call readiness success again after a later failure and
  recovery (`internal/probe.go:45-56`), which queues children again. The task
  type inference treats tasks with probes as services
  (`internal/types/task.go:202-209`), and this audit did not classify that as
  a violation of the job-only at-most-once requirement.

## Omissions and limits

- No execution, compilation, tests, fuzzing, race detection, or network
  inspection was performed, per the task.
- I did not audit process implementations, Kubernetes/container behavior,
  filesystem watcher semantics, HTTP server lifecycle, or unrelated parsers
  except where needed to assess the four stated requirements.
- The report does not identify or infer an upstream revision.
