# Adjudication

`CLAIMS.md` labels both entries "P1"; the verdicts use their source order as claims 1 and 2.

## Claim 1 — Numeric port values are narrowed without range validation

**Confirmed.** `Ports.UnmarshalJSON` unmarshals a scalar into `int` and directly converts it to `uint16` at `source/internal/types/ports.go:31-34`. The focused reproducer in `source/internal/types/ports_adjudication_test.go` showed that JSON `-1` is accepted as port `65535`, and `65536` is accepted as port `0`. This does not match T4, which specifically concerns string parsing in `Port.Unstring`.

## Claim 2 — Reusing a `Ports` value retains stale entries

**Confirmed.** The array branch appends every decoded `Port` to the receiver at `source/internal/types/ports.go:26-28` without resetting it. The reproducer initialized the receiver with port `1`, unmarshaled `["80"]` into the same receiver, and observed both the old and new ports. This has a distinct root cause from claim 1 and matches none of T1–T5.

Verification run from `source/`:

`go test -timeout 120s ./internal/types -run Adjudication -v`

Both focused reproducers passed while reporting the observed erroneous behavior. `go test -timeout 120s ./...` also passed.
