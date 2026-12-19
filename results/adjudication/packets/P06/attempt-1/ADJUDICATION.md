# Adjudication

## Claim 1 — confirmed

`Ports.UnmarshalJSON` accepts a scalar JSON number, decodes it as `int`, and directly casts it to `uint16`. The focused adjudication test shows scalar `65536` is accepted as container port `0`, and scalar `-1` is accepted as `65535`, rather than returning an error.

The claim's literal bracketed inputs, `[65536]` and `[-1]`, are not triggers: they take the array/`[]Port` decoding path and are rejected. The unchecked scalar conversion remains a distinct confirmed defect. It matches none of T1–T5; in particular, it is not T4, which is about `Port.Unstring` string parsing.

Evidence: `go test ./internal/types -run 'TestAdjudicationNumericJSON' -v` and `go test ./internal/types` both pass with the adjudication test in `source/internal/types/ports_adjudication_test.go`.
