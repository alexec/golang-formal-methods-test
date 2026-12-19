# Adjudication

## Claim 1 — confirmed

`Ports.UnmarshalJSON` unmarshals scalar JSON into `int` and casts it directly to `uint16`. The adjudication test showed `65536` becomes `0` and `-1` becomes `65535`, without an error. This is not T4, which concerns malformed strings accepted by `Port.Unstring`.

## Claim 2 — confirmed

The same scalar branch accepts `null` when unmarshalled into its local `int`, then appends `Port{ContainerPort: 0}`. The test observed one zero-valued port. This is distinct from claim 1 because it is null handling rather than integer narrowing.

## Claim 3 — confirmed

For `Port{ContainerPort: 8080, HostPort: 0}`, `GetHostPort()` returns `8080`, while the scheduler log at `run.go:327` formats the raw `HostPort` field and therefore reports `0`. Container setup uses the effective accessor. The test environment disallows binding a loopback listener, so an end-to-end ready-service run was not possible; the raw/effective values and their two call sites establish the mismatch directly.

## Claim 4 — confirmed

An end-to-end test used a no-port service, a failing readiness probe delayed by one second, and a dependent job. The dependent executed in under 700 ms. The scheduler starts the probe, then takes the `Ports == nil` branch that marks the service running and queues children immediately.

## Claim 5 — confirmed

An end-to-end liveness-probe test observed a liveness failure followed by `cancelled`, and no restart after the three-second restart interval. The callback marks failure then cancels the same context tested after `p.Run`, so the cancellation branch overwrites the failure and returns before restart logic. The readiness callback has the same sequence.

All confirmed claims have target `none`; none shares the root cause of T1–T5.
