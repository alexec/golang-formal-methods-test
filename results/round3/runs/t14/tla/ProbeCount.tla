---- MODULE ProbeCount ----
\* probe.go:45-57 ; run.go:478-497. HasPorts=FALSE models a service with readinessProbe but no ports
EXTENDS Naturals
CONSTANTS Fixed, HasPorts, FailT
VARIABLES s, f, polls, gen, everReady, notified
v == <<s,f,polls,gen,everReady,notified>>
Init == s=0 /\ f=0 /\ polls=0 /\ everReady=FALSE /\ notified=FALSE /\ gen=(IF HasPorts \/ Fixed THEN 0 ELSE 1)
Ok == polls<4 /\ f<FailT /\ polls'=polls+1 /\ s'=s+1 /\ f'=0 /\ everReady'=TRUE
   /\ gen'=(IF s+1=1 /\ ~(Fixed /\ notified) THEN gen+1 ELSE gen) /\ notified'=TRUE
Bad == polls<4 /\ f<FailT /\ polls'=polls+1 /\ s'=0 /\ f'=f+1 /\ UNCHANGED <<gen,everReady,notified>>
Next == Ok \/ Bad
Spec == Init /\ [][Next]_v
ChildrenWaitForReady == gen>0 => everReady
ChildrenStartOnce == gen<=1
====
