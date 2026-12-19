# Adjudication

## 1. Scalar JSON ports overflow by truncation — confirmed

`json.Unmarshal` of `70000` into `types.Ports` succeeds and produces container port `4464`. The scalar branch casts an `int` to `uint16` without a bounds check. This is not T4 because it does not use `Port.Unstring`.

## 2. Probe URL port overflow is accepted and clamped — confirmed

`json.Unmarshal` of `"tcp://localhost:70000"` into `types.Probe` succeeds and produces TCP port `65535`. `parsePort` ignores the range error returned by `strconv.ParseUint`. This is separate from claim 1 and from T4's `Port.Unstring` root cause.

## 3. Ports JSON unmarshalling appends to existing values — confirmed

Unmarshalling `["443"]` into a `types.Ports` already containing `80` leaves both entries. Each accepted representation appends to the receiver, rather than resetting it as ordinary JSON slice unmarshalling does.

## 4. Scheduler reports the raw host port instead of the effective port — confirmed

An object-form port with only `containerPort: 8080` retains raw `HostPort == 0`, while `GetHostPort()` returns 8080. An end-to-end scheduler test reached the all-running report and captured `http://localhost:0`; the formatter at `internal/run.go:333` directly selects the raw field.

Verification: `go test ./...` from `source/` passes. The focused repros are in `source/internal/types/claims_adjudication_test.go` and `source/internal/run_adjudication_test.go`.
