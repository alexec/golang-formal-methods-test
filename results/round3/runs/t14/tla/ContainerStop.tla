---- MODULE ContainerStop ----
\* container.go:190-195, 256-283 (stop by name), 61-79,177-189 (reuse) ; run.go:506-509
CONSTANT Fixed
VARIABLES ctr, old, new, killedNew
v == <<ctr,old,new,killedNew>>
Init == ctr="exited" /\ old="blocked" /\ new="none" /\ killedNew=FALSE
Cancel == old="blocked" /\ old'="stop" /\ new'="queued" /\ UNCHANGED <<ctr,killedNew>>
NewStart == new="queued" /\ (Fixed => old="done") /\ new'="up" /\ ctr'="running" /\ UNCHANGED <<old,killedNew>>
OldStop == old="stop" /\ old'="done" /\ killedNew'=(ctr="running") /\ ctr'="exited" /\ UNCHANGED new
Next == Cancel \/ NewStart \/ OldStop
Spec == Init /\ [][Next]_v
RestartedContainerSurvives == ~killedNew
====
