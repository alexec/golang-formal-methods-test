------------------------------ MODULE Port ------------------------------
\* internal/types/port.go String/Unstring, ports.go integer branch.
\* A port string is modelled as the sequence of its ':'-separated numbers.
EXTENDS Integers, Sequences
CONSTANTS FixOrder, FixRange
Sample == {0, 1, 80, 8080, 65535}
Ints == {-1, 0, 80, 65535, 65536, 65616, 70000}
VARIABLES kind, c, h, n
vars == <<kind, c, h, n>>
HostOf(p) == IF p.h = 0 THEN p.c ELSE p.h                        \* GetHostPort
Str(p) == IF HostOf(p) = p.c THEN <<p.c>> ELSE <<HostOf(p), p.c>> \* String
Unstr(s) == IF Len(s) = 1 THEN [c |-> s[1], h |-> s[1]]
            ELSE IF FixOrder THEN [c |-> s[2], h |-> s[1]]
            ELSE [c |-> s[1], h |-> s[2]]                         \* Unstring
Init == \/ kind="port" /\ c \in Sample /\ h \in Sample /\ n=0
        \/ kind="int" /\ c=0 /\ h=0 /\ n \in Ints
Next == UNCHANGED vars
Spec == Init /\ [][Next]_vars
P == [c |-> c, h |-> h]
Q == Unstr(Str(P))
\* container port 0 is not a valid mapping, so it is excluded
RoundTrip == (kind="port" /\ c # 0) => (Q.c = P.c /\ HostOf(Q) = HostOf(P))
\* what the integer branch does: "error" or the stored port
ParseInt == IF FixRange /\ n \notin 0..65535 THEN [err |-> TRUE, v |-> 0]
            ELSE [err |-> FALSE, v |-> n % 65536]
IntFaithful == kind="int" => (ParseInt.err \/ ParseInt.v = n)
==========================================================================
