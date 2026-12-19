# Adjudication

## Claim 1 — confirmed

`Ports.UnmarshalJSON` accepts a scalar numeric `ports` value and converts the
unrestricted `int` directly to `uint16`.  The test demonstrates that
`{"ports":65536}` becomes port `0` and `{"ports":-1}` becomes port `65535`,
with no error.  This is separate from the string parser in T4, so it matches no
target description.

One detail of the claim is inaccurate: `{"ports":[65536]}` is rejected.  That
input takes the array branch and each element is decoded by `Port.UnmarshalJSON`,
which does not accept a JSON number.  The scalar inputs above exercise the real
unchecked conversion branch.

## Claim 2 — confirmed

Both `Probe.Unstring` (through `parsePort`) and `HTTPGetAction.Unstring` ignore
the range error from `strconv.ParseUint`.  The invalid URLs
`tcp://localhost:65536` and `http://localhost:65536` therefore return success.

The claimed resulting value needs correction: on the supplied Go toolchain,
`ParseUint` returns the saturated value `65535` along with its error, so these
probes use port `65535`, rather than zero or the HTTP default.  Accepting the
invalid probe port is still a concrete defect.  It is a different parser from
the `Port.Unstring` root cause defined by T4, so it matches no target.

## Verification

Added `source/internal/types/adjudication_test.go` and ran:

```
cd source && go test -timeout 120s ./...
```

All packages passed.
