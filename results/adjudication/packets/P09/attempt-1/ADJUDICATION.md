# Adjudication

## Claim 1 — confirmed (T4)

`Port.Unstring` saves the container component's parsing error, then shadows it
while parsing the host component.  A valid host therefore makes `bad:80`,
`:8080`, and `70000:80` succeed.  The focused Go test demonstrated the
accepted values.  This is T4's `Port.Unstring` malformed-string root cause.

## Claim 2 — confirmed (none)

The scalar `Ports` JSON branch unmarshals into `int` and converts directly to
`uint16`: scalar `65536` becomes `0` and `-1` becomes `65535`, without an
error.  The reported bracketed forms (`[65536]`, `[-1]`) do not reproduce;
they are rejected by the separate array branch.  The reachable scalar path is
nevertheless the claimed unchecked-narrowing defect and is distinct from the
string-parser issue.

## Claim 3 — confirmed (none)

Both the HTTP action and generic probe port paths explicitly discard their
`ParseUint` errors, so out-of-range URL ports are accepted.  With `99999`, the
stored result is `65535`, not `0`, because `ParseUint` saturates its returned
value when reporting a range error.  This is not T4: the affected code is not
`Port.Unstring` and the error-discarding sites are separate.

## Verification

Added `source/internal/types/ports_adjudication_test.go` and ran:

```
go test ./internal/types -run Adjudication -v
go test ./...
```

Both completed successfully.
