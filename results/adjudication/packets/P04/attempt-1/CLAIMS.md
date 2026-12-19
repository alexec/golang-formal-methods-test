## Confirmed findings

### 1. Scalar JSON ports overflow by truncation

- Location: [`internal/types/ports.go:31-34`](internal/types/ports.go:31)
- Input: JSON `70000` decoded into `types.Ports`.
- Expected: reject the value because a port is represented by `uint16` and
  `70000` is outside `0..65535`.
- Observed: `json.Unmarshal` returns nil and stores container port `4464`
  (`70000` modulo `65536`). The code parses into an `int` and then casts to
  `uint16` without a range check.
- Evidence: `TestScalarPortOverflowIsSilentlyTruncated` logs
[method detail withheld]
  race test runs.

### 2. Probe URL port overflow is accepted and clamped

- Location: [`internal/types/probe.go:68-70`](internal/types/probe.go:68),
  [`internal/types/probe.go:91-94`](internal/types/probe.go:91)
- Input: JSON string `"tcp://localhost:70000"`.
- Expected: return a parse error for a port outside `0..65535`.
- Observed: parsing succeeds and the TCP probe port becomes `65535`.
  `parsePort` discards the `strconv.ParseUint` error; with bit size 16,
  `ParseUint` returns the maximum representable value along with the error.
- Evidence: `TestProbeOutOfRangePortIsSilentlyAccepted` logs
[method detail withheld]
  race runs.

### 3. Ports JSON unmarshalling appends to existing values

- Location: [`internal/types/ports.go:20-28`](internal/types/ports.go:20)
  and [`internal/types/ports.go:36-45`](internal/types/ports.go:36)
- Input/schedule: start with `types.Ports{{ContainerPort: 80}}`, then
  unmarshal JSON `["443"]` into the same value.
- Expected: JSON slice unmarshalling replaces the destination slice contents,
  leaving one port (`443`).
- Observed: the result contains both `80` and `443`, because every accepted
  representation appends to `*p` without clearing it first.
- Evidence: `TestPortsUnmarshalDoesNotClearExistingEntries` logs the two-entry
[method detail withheld]
  when a populated workflow object is unmarshalled again.

### 4. Scheduler reports the raw host port instead of the effective port

- Location: [`internal/run.go:330-334`](internal/run.go:330)
- Concrete schedule/input: a task reaches `running` (or `stalled`) while the
  requested task set is complete, and its port is represented as JSON
  `{"containerPort":8080}`. `Port.UnmarshalJSON` leaves `HostPort == 0`,
  while `GetHostPort()` correctly resolves the default to `8080`.
- Expected: the “all requested tasks are running” log should report
  `http://localhost:8080`, matching the effective port used by the process
  backends and readiness probe.
- Observed: line 333 formats `port.HostPort` directly and reports
  `http://localhost:0`. The same value is demonstrably raw/effective unequal
  in `TestObjectPortWithoutHostUsesEffectiveContainerPort`, which logs
  `raw HostPort=0, effective HostPort=8080`.
- Supporting source evidence: container and Kubernetes code use
  `GetHostPort()` for actual bindings, and the default readiness probe also
  uses `GetHostPort()`; only this scheduler status line uses the raw field.
