# Adjudication

## Claim 1 — confirmed

`Ports.UnmarshalJSON` accepts a scalar numeric `ports` field, decodes it to an unrestricted `int`, and casts it to `uint16`. `{"ports":65536}` therefore succeeds and creates container port `0`. The provided array-shaped example does not reach this branch: `{"ports":[65536]}` is rejected by `Port.UnmarshalJSON`. The scalar trigger nevertheless confirms the stated range-validation defect.

Target: none. This is numeric JSON conversion in `Ports.UnmarshalJSON`, not the `Port.Unstring` string parser described by T4.

## Claim 2 — confirmed

For `"tcp://localhost:65536"`, `url.Parse` succeeds and `strconv.ParseUint(..., 16)` yields the saturated value `65535` plus an error. `parsePort` drops the error, so `Probe.UnmarshalJSON` succeeds and produces a TCP probe for port `65535`.

Target: none. The defect is in the URI parsing helper for probes, not `Port.Unstring` as required by T4.

## Claim 3 — confirmed

`HTTPGetAction.Unstring("http://localhost:65536/health")` independently drops the `ParseUint` range error and returns success with port `65535`. It is a separate implementation and remediation site from claim 2, so it is not a duplicate.

Target: none. This is not the `Port.Unstring` parser described by T4.

## Verification

The focused repros are in `source/internal/types/claims_adjudication_test.go`. Both `go test ./internal/types -run '^TestAdjudicationClaim' -v` and `go test ./...` were run from `source/` successfully.
