# Adjudication

## Claim 1 — not confirmed

The claimed ordering cannot record C's parent generations while A is an unfinished job.  `RunSubgraph` checks every parent first; an incomplete job parent blocks C, and the loop continues before it builds or records `parentGens`.  A focused integration test makes B finish while A is still sleeping and verifies that C runs exactly once.  This is not T1.

## Claim 2 — confirmed

Numeric JSON shorthand is unmarshaled as an `int` and then cast directly to `uint16`.  The focused test demonstrates that `65536` is silently stored as 0 and `-1` as 65535.  The matching target is `none`: T4 concerns the separate string parser, which rejects both `:8080` and `70000:80` in this snapshot.

Verification: `go test -timeout 120s ./...` was run from `source/` successfully.
