## Confirmed findings

### 1. Numeric port shorthand accepts values outside `uint16`

- Location: `internal/types/ports.go:31-34`.
- Expected: successful port parsing must reject every supplied component that
  is not representable as `uint16`.
- Observed: the scalar JSON shorthand is decoded into an `int` and then cast
  to `uint16` without validation. `65536` is accepted as port `0`; `-1` is
  accepted as port `65535`.
- Failing inputs: JSON `65536` and JSON `-1` unmarshaled into `types.Ports`.
[method detail withheld]
  `json.Unmarshal(65536) succeeded ... ContainerPort:0x0` and
  `json.Unmarshal(-1) succeeded ... ContainerPort:0xffff`.

### 2. HTTP probe port parsing discards range errors

- Location: `internal/types/http_get_action.go:30-33`.
- Expected: an HTTP probe string with an out-of-range supplied port must return
  an error.
- Observed: `strconv.ParseUint`'s error is ignored, so the value becomes zero
  while `Unstring` returns nil.
- Failing input: `http://localhost:70000/path` passed to
  `types.HTTPGetAction.Unstring`.
[method detail withheld]
  returns nil.

### 3. Generic probe port parsing discards range errors

- Location: `internal/types/probe.go:68-93`.
- Expected: a supplied probe port that is not a `uint16` must make parsing
  fail.
- Observed: `parsePort` ignores `ParseUint`'s error and returns zero; the
  caller still returns nil.
- Failing input: `http://localhost:70000/path` passed to
  `types.Probe.Unstring`.
[method detail withheld]
  returns nil.
