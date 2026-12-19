# Adjudication

1. **Confirmed.** `Ports.UnmarshalJSON` accepts numeric `-1` and `65536`, then narrows them to `uint16` values `65535` and `0`. The focused test demonstrates both inputs. This is not T4 because the defective route is numeric JSON decoding rather than `Port.Unstring`.

2. **Confirmed.** A probe URL of `tcp://localhost:65536` unmarshals without error because `parsePort` drops the parse error. In this Go toolchain its stored port is `65535`, not the `0` claimed, but accepting the invalid URL port is a real defect. It is not T4 because it is not `Port.Unstring`.

3. **Confirmed — T1.** Every call to `queueChildren` advances the parent's generation. The readiness callback and a successful process exit both call that closure, and `dispatches.fresh` treats the second generation as a new request, cancelling and restarting an already-running child. The focused workflow test records two starts. It uses the equivalent no-port-service ready path because the sandbox does not permit a TCP listener; the TCP readiness callback calls the exact same closure.

Verification: `go test -timeout 120s ./...` from `source/` passed.
