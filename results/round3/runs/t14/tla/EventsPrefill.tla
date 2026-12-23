---- MODULE EventsPrefill ----
\* server.go:72-77 : channel capacity 100, no reader until line 85
EXTENDS Naturals
CONSTANT Nodes
VARIABLE sent
Init == sent=0
Send == sent<Nodes /\ sent<100 /\ sent'=sent+1
Done == sent=Nodes /\ UNCHANGED sent
Next == Send \/ Done
Spec == Init /\ [][Next]_sent
====
