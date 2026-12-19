# Adjudication

## Claim 1 — confirmed

`Ports.UnmarshalJSON` accepts scalar numeric `70000` and `-1`, casts them to
`uint16`, and produces `4464` and `65535`. The focused test demonstrates both
values. This is not T4 because the defect is in the numeric `Ports` path, not
the `Port.Unstring` string parser.

## Claim 2 — confirmed

The public task comment documents `job`, while scheduling compares the explicit
value with uppercase `TaskTypeJob`. An end-to-end scheduler test starts a
lowercase `job` build, changes a watched input of its dependent, and observes
the dependent finish before the build. The ordinary completion event alone is
not sufficient to show this because it is emitted after a job exits; the watch
event is the concrete interleaving that exposes the bad classification.

## Claim 3 — confirmed

An explicit readiness probe is started, but a Service whose `Ports` is nil is
then marked running and queues children immediately. The test's probe cannot
run until one second later, yet its dependent runs within 500ms.

## Claim 4 — confirmed

Unmarshalling `["8080"]` into a `Ports` value initially containing port 80
leaves both entries. The custom unmarshaler appends in both its array and
string-list paths rather than replacing the receiver.

## Claim 5 — confirmed

For the parsed declaration `"8080"`, the raw `HostPort` is zero while
`GetHostPort()` is 8080. The status code directly formats the raw field, so its
all-running report is `http://localhost:0`. The sandbox prohibits opening a
local listener, preventing the readiness-gated report from being executed
end-to-end here; the executed parser-state test and the direct formatting path
establish the result.

All five root causes are distinct. None matches T1–T5.
