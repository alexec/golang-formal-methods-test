# Adjudication

## Claim 1 — Numeric `ports` values outside uint16 are silently narrowed

**Verdict: confirmed.** `Ports.UnmarshalJSON` accepts a scalar number by
decoding it into `int` and then directly casting it to `uint16` at
`source/internal/types/ports.go:31-34`. Therefore the exact task JSON
`{"ports":65536}` successfully decodes with a container port of `0`, and
`{"ports":-1}` successfully decodes with a container port of `65535`.

The executable reproduction is
`source/internal/types/ports_adjudication_test.go`. It passed under
`go test -timeout 120s ./internal/types -run
TestAdjudicationNumericPortsOutsideUint16AreAccepted -v`; the complete
`go test -timeout 120s ./...` suite also passed.

This is not T4: that target is about malformed *string* port inputs handled
by `Port.Unstring`, while this root cause is scalar JSON numeric conversion in
`Ports.UnmarshalJSON`.
