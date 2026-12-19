# Adjudication

1. **Confirmed — T1.** Two parents can independently enqueue the same child. The scheduler has no state that consumes or coalesces those dependency notifications. The added bounded test observes two actual `succeeded` transitions for a no-op child.

2. **Confirmed — T2.** The stall callback checks `running` under a read lock, releases it, and later performs an unconditional `stalled` write. Completion can commit `succeeded` in that interval, after which the stale callback overwrites it.

3. **Confirmed — T3.** With port zero, no server consumes `statusEvents`; 40 no-op jobs exceed its capacity. The bounded test stays blocked until cancellation invokes the shutdown drainer.

4. **Confirmed — T4.** `Port.Unstring("not-a-port:80")` returns nil because parsing the host overwrites the container parsing error.

5. **Confirmed — none.** Numeric `Ports` shorthand accepts `70000` and casts it to `uint16`, storing `4464`. This is a separate missing range check from claim 4.

6. **Confirmed — none.** HTTP probe parsing ignores the `ParseUint` error: `http://localhost:70000` is accepted with port `65535`.

Verification: `go test ./internal -run TestAdjudication -count=10 -timeout 120s` and `go test ./... -timeout 120s` both passed. The executable checks are in `source/internal/adjudication_test.go`.
