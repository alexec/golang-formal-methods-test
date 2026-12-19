# Adjudication

## Claim 1 — confirmed (T1)

A no-port service calls `queueChildren` when it enters `running`, then calls it again after `p.Run` succeeds. Each call increments the service generation. The second child event therefore passes the freshness check and starts the already-completed child again. `TestAdjudicationServiceCompletionDispatchesChildTwice` in `source/internal/claims_adjudication_test.go` uses the claimed service/child shape plus an independent two-second hold job; it completed with `COUNT_FILE` equal to `xx`.

## Claim 2 — confirmed (none)

`Ports.UnmarshalJSON` accepts a scalar as `int` and directly casts it to `uint16`. The focused test showed successful decoding of `70000` to `4464` and `-1` to `65535`. This is distinct from T4, which is specifically the `Port.Unstring` string-parser root cause.

## Claim 3 — confirmed (none)

For `http://localhost:70000/`, both `HTTPGetAction.Unstring` and `Probe.Unstring` return nil because they discard the range error from `strconv.ParseUint`. The focused test logged a stored port of `65535` in both cases. This is a URL/probe parser defect, distinct from the `Port.Unstring` root cause in T4.

Verification: `go test ./... -timeout 120s` passed from `source/`.
