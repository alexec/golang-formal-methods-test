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
[method detail withheld]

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
[method detail withheld]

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
[method detail withheld]
