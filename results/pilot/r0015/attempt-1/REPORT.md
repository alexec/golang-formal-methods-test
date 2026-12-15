# Scheduler and port-parsing audit

Date: 2026-12-15

## Scope and method

Inspected the scheduler in `internal/run.go`, `internal/dispatch.go`, `internal/task_node.go`, `internal/dag.go`, and port/probe parsing in `internal/types`. Production files were not changed. The added artifacts are `audit/port_audit_test.go` and `internal/scheduler_audit_test.go`.

Commands run offline:

* `go test ./...` — passed before adding audit probes; the repository had no tests.
* `go test -race ./... -count=1` — production packages passed. The command including the audit package fails only on the intentional out-of-range probes.
* `go test ./internal -run TestSchedulerAudit_StallBoundary -count=1` — passed.
* `go test -race ./internal ./audit -run 'TestSchedulerAudit_StallBoundary|TestPortAudit_Whitespace' -count=1` — passed.
* `go vet ./...` — no Go vet finding was emitted. A subsequent attempt to inspect git state produced unrelated local macOS `xcrun` permission warnings; this directory is not a git checkout.

## Confirmed findings

### P1 — Numeric port values are narrowed without range validation

Location: `internal/types/ports.go:31-34`.

Expected behavior: a JSON numeric port must be an integer in the representable `uint16` port range; negative and greater-than-65535 values should return an error.

Observed behavior: the decoder unmarshals into `int`, converts directly to `uint16`, and returns success. `-1` is accepted as `ContainerPort: 65535`; `65536` is accepted as `ContainerPort: 0`. The latter can subsequently mean “default host port” through `GetHostPort`, so an invalid input can silently change routing semantics.

Concrete inputs and evidence:

* Input `-1` produces `types.Ports{types.Port{ContainerPort:0xffff, HostPort:0x0}}`.
* Input `65536` produces `types.Ports{types.Port{ContainerPort:0x0, HostPort:0x0}}`.
* `go test ./audit -run TestPortAudit_NumericPortsMustBeUint16 -count=1` fails at `audit/port_audit_test.go:17` with both observations.

### P1 — Reusing a `Ports` value retains stale entries

Location: `internal/types/ports.go:20-28` (and the scalar append at `:32-34`).

Expected behavior: decoding a new JSON array into an existing slice replaces the prior logical value, as standard `encoding/json` slice decoding does.

Observed behavior: the custom decoder appends to `*p` and never resets it. Starting with `[1]`, then decoding `["80"]`, leaves two entries: container ports 1 and 80.

Concrete input and evidence:

* Initial value: `types.Ports{{ContainerPort: 1}}`.
* Second input: `["80"]`.
* Observed value: `types.Ports{types.Port{ContainerPort:0x1, HostPort:0x0}, types.Port{ContainerPort:0x50, HostPort:0x50}}`.
* `go test ./audit -run TestPortAudit_ArrayDecodeMustReplacePreviousValue -count=1` fails at `audit/port_audit_test.go:42`.

## Scheduler result

No scheduler defect was confirmed. The review covered dependency construction/cycle detection, child-event de-duplication via parent generations, cancellation ordering, mutex/semaphore waits, readiness/liveness callbacks, stall timers, and shutdown draining. The deterministic `testing/synctest` model in `internal/scheduler_audit_test.go` passed, including the timer-to-stalled and stalled-to-running boundary. The production packages also passed the race-enabled test run; there were no pre-existing tests exercising a full process workflow, so this is not evidence of exhaustive scheduler correctness.

## Hypotheses not confirmed

* A child event can be discarded at `internal/run.go:341-353` if a parent is still blocked. This is potentially concerning, but in the examined DAG semantics another parent’s eventual success/readiness event re-queues the child; failure correctly leaves the child blocked. No concrete reachable schedule was established that loses a runnable child, so it is not reported as a finding.
* Probe parsing (`internal/types/probe.go:63-105`) ignores parse errors for the port and query parameters. This may accept malformed probe configuration, but the intended grammar and validation contract are not specified in the available task evidence; it remains a hypothesis.

## Omissions and limitations

No production changes were made. No network, containers, Kubernetes cluster, browser, or external services were used. There was no existing integration-test harness or documented workflow fixture, so scheduler execution was not tested against real host/container processes. `testing/synctest` was available in Go 1.27.4 and was used for the deterministic timer model. No upstream revision was identified.
