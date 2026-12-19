# Adjudication

## Claim 1 — confirmed

`Ports.UnmarshalJSON` decodes a scalar JSON value as `int` and casts it directly to `uint16`. The added observation test shows that `65536` succeeds as container port `0`, and `-1` succeeds as `65535`. This is numeric JSON shorthand, not the `Port.Unstring` string parser described by T4, so no target matches.

## Claim 2 — confirmed

`HTTPGetAction.Unstring("http://localhost:70000/path")` ignores `strconv.ParseUint`'s range error and returns `nil`. The observation test records the actual resulting port as `65535`; the original claim's `0` detail is inaccurate because `ParseUint` saturates its returned value on this error. This is not T4: `Port.Unstring("70000:80")` returns an error.

## Claim 3 — confirmed

`Probe.Unstring("http://localhost:70000/path")` uses its own `parsePort` helper, which separately ignores the same kind of range error, then returns success with an HTTP action using port `65535`. It is distinct from claim 2 because this code path does not call `HTTPGetAction.Unstring`; each function must be corrected independently. It does not match T4 for the same reason as claim 2.

## Evidence

Ran from `source/`:

```
go test ./internal/types -run '^TestAdjudication' -v
```

All four observation tests pass, including the control showing `Port.Unstring("70000:80")` rejects T4's example.
