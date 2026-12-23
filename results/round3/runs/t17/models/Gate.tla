---- MODULE Gate ----
\* service P with a readiness probe and job J are parents of C.
\* run.go:217-223,304-311,357-363,495-501; task_node.go:56-66; phase.go:8-16
CONSTANTS Fixed, HasPorts, CanStall
VARIABLES p, wasReady, j, ev, c, reqDone
vars == <<p,wasReady,j,ev,c,reqDone>>
Init == p="waiting" /\ wasReady=FALSE /\ j="running" /\ ev=0 /\ c="pending" /\ reqDone=FALSE
StartP == /\ p="waiting"
          /\ IF HasPorts \/ Fixed THEN p'="starting" /\ ev'=ev ELSE p'="running" /\ ev'=1
          /\ UNCHANGED <<wasReady,j,c,reqDone>>
ReadyP == p \in {"starting","stalled"} /\ p'="running" /\ wasReady'=TRUE /\ ev'=1 /\ UNCHANGED <<j,c,reqDone>>
StallP == CanStall /\ p="starting" /\ p'="stalled" /\ UNCHANGED <<wasReady,j,ev,c,reqDone>>
DoneJ == j="running" /\ j'="succeeded" /\ ev'=1 /\ UNCHANGED <<p,wasReady,c,reqDone>>
Up == p="running" \/ (p="stalled" /\ (Fixed => wasReady))
Main == ev=1 /\ ev'=0 /\ c'=(IF Up /\ j="succeeded" THEN "started" ELSE c) /\ reqDone'=(reqDone \/ Up) /\ UNCHANGED <<p,wasReady,j>>
Next == StartP \/ ReadyP \/ StallP \/ DoneJ \/ Main
Spec == Init /\ [][Next]_vars
ChildAfterReady == c="started" => wasReady
CompleteAfterReady == reqDone => wasReady
====
