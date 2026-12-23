---- MODULE AlwaysOrder ----
\* run.go:570-573, 503-511, 392/402/426, 352-362
EXTENDS Sequences
CONSTANT Fixed
VARIABLES pc, phase, ev, new, child, dropped
v == <<pc,phase,ev,new,child,dropped>>
Init == pc="succ" /\ phase="succeeded" /\ ev= <<>> /\ new="none" /\ child=FALSE /\ dropped=FALSE
S1 == pc="succ" /\ ev'=Append(ev,IF Fixed THEN "c" ELSE "a") /\ pc'="s2" /\ UNCHANGED <<phase,new,child,dropped>>
S2 == pc="s2" /\ ev'=Append(ev,IF Fixed THEN "a" ELSE "c") /\ pc'="unlocked" /\ UNCHANGED <<phase,new,child,dropped>>
Main == ev#<<>> /\ ev'=Tail(ev) /\ IF Head(ev)="a" THEN new'="queued" /\ UNCHANGED <<pc,phase,child,dropped>>
   ELSE IF phase="succeeded" THEN child'=TRUE /\ UNCHANGED <<pc,phase,new,dropped>> ELSE dropped'=TRUE /\ UNCHANGED <<pc,phase,new,child>>
New == new="queued" /\ pc="unlocked" /\ new'="run" /\ phase'="waiting" /\ UNCHANGED <<pc,ev,child,dropped>>
Next == S1 \/ S2 \/ Main \/ New
Spec == Init /\ [][Next]_v
ChildNotDropped == ~dropped
ChildQueuedBeforeRestart == new="run" => child
====
