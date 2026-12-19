# Adjudication

1. Confirmed. Numeric scalar `Ports` input is converted through `int` and wraps on conversion to `uint16`; the focused test demonstrated both `65536 -> 0` and `-1 -> 65535`.

2. Confirmed. Repeated unmarshalling into one `Ports` value retains the previous elements because both parsing paths append without a reset.

3. Confirmed. `tcp://localhost` returns no parsing error and creates a TCP probe for port zero.

4. Confirmed. A skipped `Always` task remains in `pendingTasks` with no route to restart or removal, and the scheduler test stayed blocked until externally cancelled.

5. Confirmed. A no-port service with an explicit failing readiness probe queued its dependent before that probe's first check.

6. Confirmed. The focused run logged the readiness failure, then finished with the task phase `cancelled`, proving the failed phase was overwritten.

7. Confirmed. The default-host-port value test established the raw/effective difference (`0` versus `8080`), and the binding and reporting paths use those different values. Local TCP listen is disallowed in this environment, so the fully live status-log path could not be driven here.

8. Confirmed. Duplicate dependency edges produced two completed executions of the same child command. This is target T1.

9. Duplicate of claim 5. Both behaviors arise from the same `t.Ports != nil` predicate being used where readiness-probe presence is what governs scheduling.

Verification: `go test ./internal/types ./internal -run Adjudication -count=1 -v` and `go test ./...` both passed.
