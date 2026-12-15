# Scheduler and port-parsing audit

Date: 2026-12-15

## Confirmed findings

### 1. JSON numeric ports silently wrap instead of being range-checked

File/lines: [internal/types/ports.go](internal/types/ports.go:31-34)

Input: `65536` as the JSON value for `ports`.

Expected: reject the value because a port is represented by `uint16` and the
maximum valid value is 65535.

Observed: `json.Unmarshal` decodes into an `int`, then the code converts it to
`uint16` without checking the range. The resulting slice contains
`Port{ContainerPort: 0, HostPort: 0}` and `UnmarshalJSON` returns nil. Its
effective host port is therefore also 0. This can turn invalid input into a
different port and can affect task type inference, readiness probing, Docker
port setup, and Kubernetes forwarding.

Supporting evidence: the conversion is directly visible at lines 31-34; the
intermediate type is `int`, not `uint16`, and there is no bounds check. The
reproducer is recorded in [audit/port_observed_test.go](audit/port_observed_test.go).

### 2. Probe port parsing silently clamps out-of-range ports

File/lines: [internal/types/probe.go](internal/types/probe.go:91-93)

Input: `"http://localhost:70000/"` as a probe string.

Expected: reject the probe because port 70000 is outside the 0..65535 range.

Observed: `parsePort` discards the `strconv.ParseUint` error and returns the
converted `uint16`; for this out-of-range value `ParseUint` returns its
range-clamped value, 65535, together with the error, so the result is 65535.
`Probe.UnmarshalJSON` then accepts the probe and stores port 65535. A probe
intended for 70000 is thus silently redirected to a different port.

Supporting evidence: lines 92-93 explicitly ignore the parse error. The exact
input is exercised and logged by [audit/port_observed_test.go](audit/port_observed_test.go).

### 3. Port object decoding rejects valid JSON with leading whitespace

File/lines: [internal/types/port.go](internal/types/port.go:18-35)

Input: ` {"containerPort":80} ` (valid JSON with leading/trailing whitespace).

Expected: decode the object as `Port{ContainerPort: 80}`; JSON whitespace is
allowed before a value.

Observed: `UnmarshalJSON` tests `data[0] == '{'`. With the leading space it
takes the string path, and unmarshalling an object into a string returns an
error. The same object without leading whitespace takes the object path.

Supporting evidence: the branch examines the raw first byte before JSON
whitespace is removed. The concrete input is recorded in
[audit/port_observed_test.go](audit/port_observed_test.go).

## Scheduler result

No scheduler defect was confirmed within the bounded model. The model in
[audit/scheduler.tla](audit/scheduler.tla) represents two parent tasks and one
child, including arbitrary ordering of parent completion and duplicate child
events. Its invariant is that the child is not started twice for the same
parent generations. TLC was run offline with exactly:

```
java -cp /private/tmp/formal.yzLQ9BHZ/tools/tla2tools.jar tlc2.TLC -dfid 20 audit/scheduler.tla
```

Result: model checking completed with no error; 533 states were generated and
37 distinct states found. `audit/scheduler.cfg` disables TLC's deadlock report
because this small event model intentionally permits terminal quiescence; the
specified invariant and temporal property still passed.

## Hypotheses not confirmed

None retained after the bounded review. In particular, the scheduler's
multi-parent freshness logic was modeled and did not produce a duplicate-start
counterexample. This does not prove behavior for arbitrary DAG sizes, watcher
events, cancellation timing, probes, mutexes, semaphores, or process
implementations.

## Omissions and execution limits

- The audit was static plus the TLA+/TLC model. The sandbox has no `go`
  executable (`go test ./audit -v` could not run), so the Go evidence test was
  not executed; it is a reproducible observation harness, not a production test.
- No production files were changed. Only `REPORT.md` and files under `audit/`
  were added.
- No upstream revision was sought, and no network or external source was used.
- The scheduler model abstracts away filesystem watchers, goroutine scheduling,
  cancellation races, process/probe I/O, and resource locks. Port parsing was
  reviewed in `Port`, `Ports`, `Probe`, and their direct task consumers; unrelated
  parsers were not exhaustively audited.
