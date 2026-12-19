# Adjudication

## 1. Duplicate child dispatch — confirmed (T1)

A successful readiness callback queues every child at `internal/run.go:439-443`.
The same service's successful completion queues them again at `522-526`. The
event handler has no succeeded/final-state rejection before starting a queued
task (`343-350`). Thus a child can finish after the first queue and be started
again from the completion queue. The included end-to-end test requires a local
TCP readiness listener; it is skipped here because this sandbox prohibits TCP
binds, but it records the concrete reproduction.

## 2. Stale stall status — confirmed (T2)

The timer reads the phase under one lock operation and writes `stalled` under a
later one. Completion can write `succeeded` in between. The focused test gates
that exact midpoint and finishes with `stalled` after setting `succeeded`.

## 3. UI-disabled status channel — not confirmed

The capacity can be reached, but it is not a permanent scheduler deadlock in
the claimed workflow. On cancellation, `RunSubgraph` starts a goroutine that
drains both event channels before `wg.Wait`. The 34-independent-noop-job test
with `port = 0` completed successfully within its deadline.

## 4. Discarded first string-port error — confirmed (T4)

The `case 2` short declaration creates a new `err` for the host component and
returns it, discarding an error from the container component. `abc:123`,
`:8080`, and `70000:80` all return nil.

## 5. Numeric port narrowing — confirmed (none)

The numeric `Ports.UnmarshalJSON` branch unmarshals to `int` and converts to
`uint16` without a bounds check. Numeric JSON `65536` succeeds and becomes
container port zero. This is separate from claim 4 and does not match the
string-parser-only T4 target.

## Verification

`go test -timeout 120s ./...` was run from `source/` successfully. The
adjudication tests are in `source/internal/adjudication_test.go`.
