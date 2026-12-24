-------------------------------- MODULE Ports --------------------------------
\* types/port.go, types/ports.go, types/probe.go:91. A port string is a sequence of
\* numbers, e.g. "8080:80" = <<8080,80>>. Each state is one input.
EXTENDS Integers, Sequences
CONSTANT Fix
Nums == {-1, 0, 80, 443, 8080, 65535, 65536, 70000}
VARIABLES kind, x, y
Init == kind \in {"pair","single","int","probe","object"} /\ x \in Nums /\ y \in Nums
Next == UNCHANGED <<kind,x,y>>
Valid(v) == v \in 1..65535
Host(p) == IF p.h = 0 THEN p.c ELSE p.h
String(p) == IF Host(p) = p.c THEN <<p.c>> ELSE <<Host(p), p.c>>       \* port.go:62
Unstring(s) == IF Len(s) = 1 THEN [c |-> s[1], h |-> s[1]]
               ELSE IF Fix THEN [c |-> s[2], h |-> s[1]] ELSE [c |-> s[1], h |-> s[2]] \* 44,54
RoundTrip == (kind="pair" /\ Valid(x) /\ Valid(y)) =>
               LET p == [c |-> x, h |-> y] IN Unstring(String(p)) = p
\* Ports.UnmarshalJSON, bare number (ports.go:31-34); -1 = rejected
IntForm(i) == IF Fix /\ ~Valid(i) THEN -1 ELSE i % 65536
IntRejectsOutOfRange == (kind="int" /\ x \notin 0..65535) => IntForm(x) = -1
\* parsePort: strconv.ParseUint(s,10,16) gives 65535 and ErrRange when too large; error dropped
ParsePort(v) == IF v > 65535 THEN (IF Fix THEN -1 ELSE 65535) ELSE v
ProbeRejectsOutOfRange == (kind="probe" /\ x > 65535) => ParsePort(x) = -1
\* run.go:327 prints port.HostPort; bare number and {containerPort: N} leave HostPort 0
Printed(p) == IF Fix THEN Host(p) ELSE p.h
PrintedPortIsHostPort == (kind \in {"int","object"} /\ Valid(x)) =>
                           LET p == [c |-> x, h |-> 0] IN Printed(p) = Host(p)
==============================================================================
