## Confirmed findings

### 1. Numeric port-list values are accepted outside the uint16 port range

- Location: `internal/types/ports.go:31-34`.
- Expected: a port value must be rejected unless it is a valid port number (1 through 65535; at minimum it must fit the `uint16` representation). An out-of-range JSON value must not silently become another port.
- Observed: the numeric branch unmarshals into an unrestricted Go `int`, casts it to `uint16`, and returns nil. The conversion wraps modulo 65536.
- Failing input: `{"ports": [65536]}`. The resulting port is `ContainerPort == 0`, with no unmarshal error. `{"ports": [65537]}` becomes `ContainerPort == 1`. `{"ports": [0]}` is also accepted.
[method detail withheld]

### 2. Probe URI port parsing ignores range/parse errors

- Location: `internal/types/probe.go:68-70, 91-94`.
- Expected: an invalid or out-of-range URI port must produce an error, rather than selecting a different endpoint.
- Observed: `parsePort` discards `strconv.ParseUint`'s error and returns the truncated `uint16` value. `Probe.Unstring` then returns the earlier `url.Parse` error value, which is nil for a URI with a numerically oversized port.
- Failing input: `"tcp://localhost:65536"`. `Probe.UnmarshalJSON`/`Unstring` accepts it and creates a TCP probe for port `65535`, not port `65536` and not an error. The same issue applies to an HTTP probe URI.
[method detail withheld]

### 3. HTTP action URI parsing likewise ignores port errors

- Location: `internal/types/http_get_action.go:24-32`.
- Expected: `HTTPGetAction.Unstring` must reject a port that cannot be represented as a valid `uint16` port.
- Observed: it ignores the `ParseUint` error and returns nil after storing the converted value.
- Failing input: `"http://localhost:65536/health"`. It is accepted with `Port == 65535`; an oversized port is silently redirected to a different endpoint.
- Supporting evidence: same unchecked `ParseUint(..., 16)` conversion at the cited lines. This is a separate parsing entry point from `Probe.Unstring`.
