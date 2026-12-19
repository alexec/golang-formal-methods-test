# Adjudication

1. **Confirmed — T1.** Independent parent notifications enqueue the same child without a deduplication or terminal-state guard. The focused test uses ten service parents and one default job child; the child appends to a file at least twice despite having no watcher or restart policy. The all-job schedule in the claim is not the reliable form of the trigger, because an early event is blocked until all job parents finish.

2. **Confirmed — T2.** The stall callback's phase read and `stalled` write are separately locked operations. A completion update can occur between them, after which the timer writes `stalled` over `succeeded`. The focused test controls precisely that source-level interleaving.

3. **Confirmed — T3.** With the UI disabled there is no normal receiver for `statusEvents`. Shared-mutex jobs produce enough status updates to fill the channel and prevent normal completion; cancellation is required to enter the drain path. Plain no-op jobs make the claimed count less deterministic, but do not change the root cause.

4. **Confirmed — none.** Numeric JSON ports are decoded as `int` and then cast to `uint16` with no bounds check. `65536` becomes `0` and `-1` becomes `65535`. This is not T4, which specifically concerns the string `Port.Unstring` parser.

5. **Confirmed — none.** The HTTP and probe URL parsers ignore `ParseUint` range errors. URLs using port `70000` are accepted and store `65535` (the saturated result returned with the ignored error), rather than zero as stated in the claim. This is distinct from the direct numeric JSON cast in claim 4.

Focused evidence is in `source/internal/adjudication_test.go`. `go test ./...` passes.
