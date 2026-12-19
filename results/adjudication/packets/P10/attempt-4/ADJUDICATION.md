# Adjudication

## 1. Numeric port input silently wraps instead of rejecting out-of-range values — confirmed

`Ports.UnmarshalJSON` first accepts any JSON scalar that `encoding/json` can
decode into an `int`, then converts it directly to `uint16`. The focused test
decoded `70000`, `-1`, and `null` without error and observed container ports
`4464`, `65535`, and `0`. This is not T4: T4 concerns malformed strings in
`Port.Unstring`, whereas this is the numeric `Ports` path.

## 2. Reusing a `Ports` value across JSON unmarshalling appends stale ports — confirmed

The custom unmarshaler appends each newly decoded item but does not reset the
receiver. Decoding `["80"]` and then `["443"]` into one `Ports` value left
both entries present. This is an independent state-retention defect.

## 3. An explicitly empty `ports` list prevents a service from releasing dependents — not confirmed

The claimed nil-versus-empty premise does not hold for this custom unmarshaler.
When JSON decodes `ports: []`, it decodes into a temporary empty slice and then
appends no elements to the receiver, leaving `Task.Ports` nil. The scheduler
therefore takes the no-ports path and queues the dependent. The focused run
observed `no ports to expose` and a child log containing `child-ran`.

## 4. Scheduler status output prints zero for default host ports — confirmed

The numeric input `ports: 8080` produces `HostPort == 0` and
`GetHostPort() == 8080`. The running-task announcement formats the raw
`HostPort` field, so it announces `localhost:0` rather than the effective
port. A full readiness-driven scheduler run was not possible because this
sandbox prohibits local TCP listeners; the parser behavior was executed and
the final formatting expression is direct. The object-form aside in the claim
is unnecessary and does not parse through `Ports.UnmarshalJSON`.

Verification: `cd source && go test ./... -timeout 120s -count=1 -v` passed.
