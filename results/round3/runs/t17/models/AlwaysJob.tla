---- MODULE AlwaysJob ----
\* job P (restartPolicy Always) is the parent of C. run.go:507-515,574-577
EXTENDS Sequences
CONSTANT Fixed
VARIABLES pc, phase, ev, run2, c, handled
vars == <<pc,phase,ev,run2,c,handled>>
Init == pc="succ" /\ phase="succeeded" /\ ev= <<>> /\ run2="no" /\ c="pending" /\ handled=FALSE
Send1 == pc="succ" /\ pc'="mid" /\ ev'=Append(ev,IF Fixed THEN "child" ELSE "P") /\ UNCHANGED <<phase,run2,c,handled>>
Send2 == pc="mid" /\ pc'="unlocked" /\ ev'=Append(ev,IF Fixed THEN "P" ELSE "child") /\ UNCHANGED <<phase,run2,c,handled>>
Run2 == run2="queued" /\ pc="unlocked" /\ run2'="on" /\ phase'="waiting" /\ UNCHANGED <<pc,ev,c,handled>>
Main == /\ ev#<<>> /\ ev'=Tail(ev) /\ UNCHANGED <<pc,phase>>
        /\ IF Head(ev)="P" THEN run2'="queued" /\ UNCHANGED <<c,handled>>
           ELSE handled'=TRUE /\ c'=(IF phase="succeeded" THEN "started" ELSE c) /\ UNCHANGED run2
Next == Send1 \/ Send2 \/ Run2 \/ Main
Spec == Init /\ [][Next]_vars
ChildStarts == handled => c="started"
====
