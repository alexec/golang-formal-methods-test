------------------------------- MODULE Port -------------------------------
\* internal/types/port.go:42-76, ports.go:20-49, run.go:327. "Strings" are token tuples:
\* <<a>> for "a", <<a,b>> for "a:b". Small port range stands for uint16 round trip.
EXTENDS Integers, Sequences
CONSTANTS P, FixOrder, FixRange, FixDisplay
VARIABLES c, h, n
Host(cp, hp) == IF hp = 0 THEN cp ELSE hp                       \* GetHostPort
Str(cp, hp) == IF Host(cp, hp) = cp THEN <<cp>>                 \* String
               ELSE IF FixOrder THEN <<cp, Host(cp, hp)>> ELSE <<Host(cp, hp), cp>>
Unstr(s) == IF Len(s) = 1 THEN <<s[1], s[1]>> ELSE <<s[1], s[2]>> \* Unstring
Init == c \in 1..P /\ h \in 0..P /\ n \in {-1, 1, 8080, 65535, 65536, 65537, 73616}
Next == UNCHANGED <<c, h, n>>
Spec == Init /\ [][Next]_<<c, h, n>>
\* host port 0 means "same as container", so effective host ports are compared
RoundTrip == LET r == Unstr(Str(c, h)) IN r[1] = c /\ Host(r[1], r[2]) = Host(c, h)
\* bare JSON integer: uint16(i) conversion at ports.go:33
IntAccepted == IF FixRange THEN n \in 0..65535 ELSE TRUE
IntParse == IntAccepted => n % 65536 = n
\* run.go:327 prints port.HostPort in the URL
Shown == IF FixDisplay THEN Host(c, h) ELSE h
UrlOK == Shown = Host(c, h)
=============================================================================
