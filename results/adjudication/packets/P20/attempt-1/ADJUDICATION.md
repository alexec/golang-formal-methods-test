# Adjudication

## Claim 1 — confirmed

`Ports.UnmarshalJSON` accepts JSON number `65536` and returns no error while
storing container port `0`; it likewise accepts `-1` and stores `65535`.  The
direct `uint16` conversion has no range validation.  This is not T4, which is
specifically about the string `Port.Unstring` parser.

## Claim 2 — confirmed

`Probe.Unstring("tcp://localhost:65536")` returns nil even though the supplied
port is outside uint16 range. `parsePort` discards `ParseUint`'s error and the
method returns the prior (nil) URL parsing error. The stored port is `65535`,
not `0`: `ParseUint` returns the maximum value along with its range error.
This is not one of T1–T5.

## Claim 3 — confirmed

`HTTPGetAction.Unstring("http://localhost:65536/path")` also returns nil and
stores `65535`, because it independently discards its `ParseUint` error. The
same saturation correction applies to the claim's stated stored value. This is
a separate parsing function and conversion site from claim 2, so it is not a
duplicate. It does not match T1–T5.

The focused reproductions are in
`source/internal/types/ports_adjudication_test.go`. Both `go test ./... -timeout
120s` and the focused test run pass.
