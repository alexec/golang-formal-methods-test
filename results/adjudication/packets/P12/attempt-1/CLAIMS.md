## Confirmed findings

### 1. Numeric JSON ports are narrowed without range validation

Location: [internal/types/ports.go:31-34](internal/types/ports.go:31) (the
single-port conversion is also exposed through [internal/types/port.go:18-35](internal/types/port.go:18)).

Expected behaviour: a port supplied as a JSON number must be rejected unless it
is in the valid TCP/UDP port range (normally 1..65535; at minimum it must not
be outside uint16). The parser should not return a successful `Ports` value for
an out-of-range number.

Observed behaviour: `Ports.UnmarshalJSON` decodes into an unrestricted `int`
and then executes `uint16(i)` without checking the range. Consequently:

* `[65536]` is accepted and produces `ContainerPort == 0`;
* `[-1]` is accepted and produces `ContainerPort == 65535`.

Concrete failing inputs: JSON `{"ports":[65536]}` and
`{"ports":[-1]}`. The former can reach container/Kubernetes port setup as port
zero; the latter silently requests port 65535 rather than reporting malformed
input. String input behaves differently: `"65536"` is rejected by
`strconv.ParseUint(..., 16)` in [internal/types/port.go:42-53](internal/types/port.go:42).

Supporting evidence:

[method detail withheld]
  checks agreement with the valid-range predicate over `{0,1,65535,65536}`.
* Running the required form
[method detail withheld]
  executable (`zsh: command not found: go`).

## Confirmed probe-parsing consequence

### 2. Invalid probe ports are silently converted to port zero/default port

Location: [internal/types/probe.go:63-93](internal/types/probe.go:63), especially
`parsePort` at lines 91-93; the HTTP-specific equivalent ignores the parse error
at [internal/types/http_get_action.go:24-32](internal/types/http_get_action.go:24).

Expected behaviour: `tcp://localhost:65536` and
`http://localhost:65536` should be rejected as invalid probe specifications.

Observed behaviour: `parsePort` discards `strconv.ParseUint`’s error and returns
zero. `Probe.Unstring` therefore succeeds for `tcp://localhost:65536` and
stores port zero. For HTTP probes, `HTTPGetAction.Unstring` does the same; later
`GetPort` treats zero as “unspecified” and uses port 80 (or 443 for HTTPS), so
an explicitly invalid port can probe a different port.

Concrete failing inputs: `tcp://localhost:65536` and
`http://localhost:65536`. The isolated test records these cases in
[method detail withheld]
unchecked range/error defect as finding 1, but it affects a separate parser and
has a distinct externally observable consequence.
