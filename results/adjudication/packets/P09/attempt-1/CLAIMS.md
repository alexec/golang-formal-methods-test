## Confirmed findings

### 1. Two-component port strings can accept an invalid container port

File: [internal/types/port.go](internal/types/port.go:42)

Expected: every supplied component of `container:host` must parse as a base-10
uint16, otherwise `Unstring` must return an error.

Observed: `Unstring("bad:80")` returns nil and stores `ContainerPort == 0` and
`HostPort == 80`. Line 44 stores the first parse error in `err`, but line 51
uses `:=` to replace that error with the host parse result; line 53 then returns
the successful host result. `Unstring("80:bad")` does return an error.

Concrete failing input: `bad:80`.

[method detail withheld]

```
State 1: input = "bad:80", accepted = FALSE, container = 0, host = 0
State 2: input = "bad:80", accepted = TRUE,  container = 0, host = 80
[method detail withheld]
```

### 2. Numeric JSON ports are narrowed without uint16 validation

File: [internal/types/ports.go](internal/types/ports.go:31)

Expected: a numeric supplied port is accepted only when it is in uint16 range.

Observed: JSON is decoded into an unrestricted Go `int`, then cast to uint16
without checking range. `{"ports": [65536]}` (or the equivalent direct
`Ports` JSON) is accepted and becomes port 0; `[ -1 ]` is accepted and becomes
65535.

Concrete failing inputs: `[65536]` and `[-1]`.

### 3. HTTP and generic probe port parsing silently converts invalid ports to 0

Files: [internal/types/http_get_action.go](internal/types/http_get_action.go:24)
and [internal/types/probe.go](internal/types/probe.go:91).

Expected: a supplied port that is not a uint16 must make parsing fail.

Observed: `HTTPGetAction.Unstring` discards the `ParseUint` error at line 30
and returns nil. `parsePort` does the same at lines 92-93. For example,
`HTTPGetAction.Unstring("http://localhost:99999/")` returns nil with port 0;
the corresponding probe form also silently produces port 0.

Concrete failing inputs: `http://localhost:99999/` and a probe string with
port `99999` (for example `tcp://localhost:99999`).
