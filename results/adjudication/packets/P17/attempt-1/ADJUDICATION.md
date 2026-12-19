# Adjudication

1. Confirmed. The probe URL parsers discard the conversion error for an
   out-of-range port. `tcp://localhost:99999` succeeds and stores 65535, so it
   is still an invalid configuration accepted as a different endpoint. The
   claimed port-zero detail is inaccurate for that input; non-numeric URL
   ports are rejected by `url.Parse` first. This is not T4, which concerns
   `Port.Unstring`.

2. Confirmed. The focused service test makes the readiness TCP probe fail.
   Its callback records `failed` and cancels the run; after the process stops,
   the cancellation branch changes the final phase to `cancelled`, bypassing
   the failure and restart branch. This is not the stall-timer race in T2.

3. Confirmed. For the valid object port form `{ "containerPort": 8080 }`,
   the raw `HostPort` is zero while `GetHostPort()` correctly defaults it to
   8080. The status loop formats the raw field, therefore it announces port
   zero once the service is ready. String shorthand `"8080"` does not have
   this problem because its parser sets `HostPort` explicitly. The sandbox
   disallows loopback binds, so the ready-state integration setup could not be
   run here; the input invariant and actual formatting line were checked.

4. Confirmed. Scalar JSON `70000` decodes as an `int`, is narrowed directly
   to `uint16`, and becomes 4464 without an error. This is distinct from the
   probe-parser issue and from `Port.Unstring`, so it has no target match.

Focused adjudication tests are in `source/internal/claims_adjudication_test.go`
and `source/internal/types/claims_adjudication_test.go`. Both those tests and
the full suite passed with `go test ./... -count=1 -timeout 120s`.
