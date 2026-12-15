# Audit report

Scope: scheduler and port parsing. Production files were not modified. Audit
artifacts are in [`audit/repro_test.go`](audit/repro_test.go) and
[`audit/synctest_test.go`](audit/synctest_test.go).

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
  `70000 accepted as container port 4464` and passes in both the normal and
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
  `70000 accepted and probe port became 65535`; it passes under normal and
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
  result and passes under normal and race runs. This can retain stale ports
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

## Hypotheses not confirmed

- There may be a startup race around the `go StartServer(...)` call and the
  later `wg.Wait()`: `StartServer` performs `wg.Add(1)` in its goroutine,
  while an already-cancelled context can make the main loop wait first. I did
  not obtain a deterministic failing schedule or race report, so this remains
  a hypothesis.
- File-watcher receives are not checked for a closed `watcher.Events` channel,
  which could produce a busy loop after closure. I did not confirm a reachable
  production schedule that closes it during a run.

## Verification and omissions

Commands run offline:

```text
go test -v ./audit
go test -race ./...
```

Both completed successfully. `audit/synctest_test.go` exercised
`testing/synctest` with a deterministic timer; no production timing behavior
was changed. There were no existing tests to extend, and no Docker or
Kubernetes integration tests were run because the audit stayed offline and
the repository contains no test fixtures for those backends. No upstream
revision was investigated.
