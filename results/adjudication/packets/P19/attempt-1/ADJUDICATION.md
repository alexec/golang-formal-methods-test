# Adjudication

## 1. Confirmed — T4

`Port.Unstring` overwrites the failed container-side parse error with the host-side parse result.  The added test demonstrates that `bad:123`, `:8080`, and `70000:80` all return nil errors.  This is the invalid string-port parser defect described by T4.

## 2. Confirmed — no target match

The scalar-number path decodes into `int` and immediately casts to `uint16`.  The test shows JSON `65536` is accepted as container port 0.  This is a different validation omission from claim 1 and is not the string parser covered by T4.

## 3. Confirmed — no target match

Numeric scalar JSON (`8080`) succeeds, but the equivalent numeric array (`[8080]`) fails because array elements use `Port.UnmarshalJSON`, which only accepts strings or objects.  The dedicated unmarshalling test reproduces both outcomes.

## 4. Confirmed — no target match

A default-host port has `HostPort == 0`; `GetHostPort` converts that representation to the container port.  The all-running logger instead formats the raw `HostPort`, so the stated scalar-port scenario logs port 0.  A complete listener-backed scheduler test is unavailable in this sandbox because local TCP bind is prohibited, but the decoder state and production formatting expression are deterministic.

## 5. Confirmed — no target match

The no-port service path sets the service to running and queues its children independently of an explicit readiness probe.  The scheduler test supplies a two-second delayed probe and shows the dependent job completes in roughly 0.01 seconds, before readiness can run.

## Verification

Ran from `source/`:

`go test -count=1 -timeout 120s -v ./internal/types ./internal`

`go test -count=1 -timeout 120s ./...`
