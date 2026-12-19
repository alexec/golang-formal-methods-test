## Confirmed findings

### 1. Numeric `ports` values outside uint16 are silently narrowed

- **Location:** `internal/types/ports.go:31-34`
- **Expected:** A port is accepted only when every supplied component parses as
  an unsigned 16-bit integer. Values below 0 or above 65535 must make parsing
  fail.
- **Observed:** The scalar JSON form is decoded into an `int`, then converted
  directly to `uint16`. The conversion is unchecked and can wrap/truncate.
- **Concrete failing input:**

  ```json
  {"ports": 65536}
  ```

  `json.Unmarshal` into `int` succeeds, the conversion stores container port
  `0`, and `Ports.UnmarshalJSON` returns `nil`. Likewise, `{"ports": -1}` is
  accepted and stores `65535`.
- **Supporting evidence:** Lines 31-34 use `var i int`, `json.Unmarshal(data,
  &i)`, and `uint16(i)`; unlike `Port.Unstring` at
  `internal/types/port.go:44` and `:54`, there is no `strconv.ParseUint(...,
  16)` and no range/error check.
