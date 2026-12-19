# Adjudication

## Claim 1 — confirmed (T5)

`setNodeStatus(..., "succeeded", ...)` publishes a completion event before calling the task's success hook. The event loop can observe that the requested job is complete and cancel the graph; the task goroutine then supplies that cancelled context to `runLifecycleHook`. `internal/run_adjudication_test.go` runs this schedule using a marker-writing hook. The workflow succeeds but the marker is absent. The test passed 50 repetitions with `go test -timeout 120s`.

## Claim 2 — confirmed (none)

`Ports.UnmarshalJSON` decodes a numeric value as `int` and casts it straight to `uint16`. `internal/types/types_adjudication_test.go` shows that JSON `70000` succeeds as port `4464`, and `-1` succeeds as port `65535`. This is separate from T4, which concerns `Port.Unstring`'s string-input path.

## Claim 3 — confirmed (none)

`Probe.Unstring("tcp://localhost:65536")` returns nil because `parsePort` ignores `strconv.ParseUint`'s range error. The focused test verifies that it creates a TCP probe with port `65535`. The reported acceptance defect is real, though the claim's stated resulting value of zero is not: Go returns the saturated value alongside the discarded error.

Verification: `go test -timeout 120s ./...` from `source/` passed.
