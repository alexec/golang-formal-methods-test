# Adjudication

1. Confirmed. Scalar `Ports` decoding casts an unchecked `int` to `uint16`; `65536` is accepted as container port `0`.

2. Confirmed. Re-unmarshalling an array into an existing `Ports` value retains the old entries and appends the decoded ones.

3. Confirmed, with a correction to the reported result. A probe URL containing `65536` is accepted because the parse error is ignored, but it becomes port `65535`, not port `0`.

4. Confirmed for a non-nil empty `Ports` value. The service remains `starting` with no readiness probe, so it never queues its child; the bounded integration test shows the child does not execute. A newly JSON-decoded `ports: []` instead leaves `Ports` nil, so that particular serialized input does not reproduce it.

The reproductions are in `source/internal/adjudication_test.go` and `source/internal/types/adjudication_test.go`. Both the focused adjudication tests and the complete Go suite passed with `-timeout 120s`.
