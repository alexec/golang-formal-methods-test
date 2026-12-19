# Adjudication

## 1. JSON numeric ports silently wrap instead of being range-checked — confirmed

`Ports.UnmarshalJSON` first unmarshals a scalar into `int` and then casts it to
`uint16` without a range check. The focused test unmarshaled `65536` and showed
that it succeeds as a zero-valued `Port`. This is not T4 because the affected
path is numeric JSON decoding rather than `Port.Unstring`.

## 2. Probe port parsing silently clamps out-of-range ports — confirmed

The focused test unmarshaled `"http://localhost:70000/"` into `Probe`. It
succeeded and retained port `65535`: `parsePort` ignores `ParseUint`'s range
error and uses the returned saturated value. This is not T4 because the code is
the separate probe URL parser, not `Port.Unstring`.

## 3. Port object decoding rejects valid JSON with leading whitespace — not confirmed

The claimed JSON input succeeds through `json.Unmarshal` and produces
`Port{ContainerPort: 80}`. Although a direct call to `Port.UnmarshalJSON` with
untrimmed whitespace takes the wrong branch, the standard JSON decoder removes
the surrounding whitespace before calling the method, so that is not a trigger
for the claimed decoding defect.

## Evidence

`go test ./internal/types` passed, including the focused tests in
`source/internal/types/adjudication_test.go`.
