## Confirmed findings

### P1 — Numeric port values are narrowed without range validation

Location: `internal/types/ports.go:31-34`.

Expected behavior: a JSON numeric port must be an integer in the representable `uint16` port range; negative and greater-than-65535 values should return an error.

Observed behavior: the decoder unmarshals into `int`, converts directly to `uint16`, and returns success. `-1` is accepted as `ContainerPort: 65535`; `65536` is accepted as `ContainerPort: 0`. The latter can subsequently mean “default host port” through `GetHostPort`, so an invalid input can silently change routing semantics.

Concrete inputs and evidence:

* Input `-1` produces `types.Ports{types.Port{ContainerPort:0xffff, HostPort:0x0}}`.
* Input `65536` produces `types.Ports{types.Port{ContainerPort:0x0, HostPort:0x0}}`.
[method detail withheld]

### P1 — Reusing a `Ports` value retains stale entries

Location: `internal/types/ports.go:20-28` (and the scalar append at `:32-34`).

Expected behavior: decoding a new JSON array into an existing slice replaces the prior logical value, as standard `encoding/json` slice decoding does.

Observed behavior: the custom decoder appends to `*p` and never resets it. Starting with `[1]`, then decoding `["80"]`, leaves two entries: container ports 1 and 80.

Concrete input and evidence:

* Initial value: `types.Ports{{ContainerPort: 1}}`.
* Second input: `["80"]`.
* Observed value: `types.Ports{types.Port{ContainerPort:0x1, HostPort:0x0}, types.Port{ContainerPort:0x50, HostPort:0x50}}`.
[method detail withheld]
