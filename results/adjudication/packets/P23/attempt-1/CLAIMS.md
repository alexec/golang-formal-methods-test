## Confirmed findings

### 1. A job with multiple parents can run successfully twice

File/lines: [internal/run.go](internal/run.go:361), [internal/run.go](internal/run.go:365), [internal/run.go](internal/run.go:369); the predicate is implemented in [internal/dispatch.go](internal/dispatch.go:16).

Expected: without a restart or watcher, a job should succeed at most once.

Observed: for `A -> C` and `B -> C`, process B's child event before A completes.
At C's first event, `parentGens` is `{A:0,B:1}` and is recorded. After A
completes, C receives another child event; `parentGens` is `{A:1,B:1}`. The
`fresh` loop sees `A:1 > seen[A]:0` and starts C again. This is a successful
double dispatch, not a restart or watcher event.

[method detail withheld]

## Confirmed port parsing defect

### 2. Numeric port shorthand accepts values outside uint16

File/lines: [internal/types/ports.go](internal/types/ports.go:31).

Expected: successful port parsing requires every supplied component to parse as
uint16; `65536` and `-1` must be rejected.

Observed: numeric shorthand is first decoded into `int`, then converted to
`uint16` without range validation at lines 32--34. Thus JSON `65536` is accepted
and stored as container port `0` (and a negative value is likewise converted).
This can cause an invalid input to be treated as a valid port specification.

[method detail withheld]
observation (`65536` returns no error and produces port 0). The Go toolchain is
not installed in this sandbox (`go: command not found`), so that test could not
[method detail withheld]
`uint16` conversion in the cited code.
