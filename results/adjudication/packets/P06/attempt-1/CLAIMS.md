## Confirmed finding

### 1. Out-of-range numeric JSON ports are accepted and wrapped

File: `internal/types/ports.go:31-34`

Expected: every supplied port component must parse as a uint16; a value outside `[0, 65535]` must return an error.

Observed: numeric JSON is decoded into an `int`, then converted directly with `uint16(i)`, and the function returns nil. On Go's integer conversion semantics, `65536` becomes `0` and `-1` becomes `65535`.

Concrete failing inputs:

```json
[65536]
[-1]
```

Both are accepted by this path. The first is stored as container port `0`; the second is stored as `65535`. For comparison, `[65535]` is valid and should remain valid.

Supporting evidence:

* Source lines 31-34 decode to `int`, cast to `uint16`, append, and return nil without a range check.
[method detail withheld]

  ```text
[method detail withheld]
  State 1: supplied = 65536, value = 0, accepted = FALSE
  State 2: supplied = 65536, value = 0, accepted = TRUE
  ```

[method detail withheld]

Impact: invalid ports can silently become port zero or another wrapped port, violating the stated parsing requirement and potentially changing service classification/routing.
