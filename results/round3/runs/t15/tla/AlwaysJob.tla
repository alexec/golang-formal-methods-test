------------------------------ MODULE AlwaysJob ------------------------------
\* Job P with restartPolicy Always and child C (run.go:510-518,577-580).
\* The 3 s sleep is modelled as: the timer fires only when the main loop is idle.
EXTENDS Sequences, Naturals
CONSTANT Fix
VARIABLES phase, pc, ev, childRan
vars == <<phase,pc,ev,childRan>>
Init == phase="running" /\ pc="run" /\ ev= <<>> /\ childRan=FALSE
Succeed == pc="run" /\ phase'="succeeded" /\ pc'=(IF Fix THEN "queue" ELSE "sleep") /\ UNCHANGED <<ev,childRan>>
Sleep == pc="sleep" /\ ev= <<>> /\ ev'=Append(ev,"P") /\ pc'=(IF Fix THEN "end" ELSE "queue") /\ UNCHANGED <<phase,childRan>>
Queue == pc="queue" /\ ev'=Append(ev,"C") /\ pc'=(IF Fix THEN "sleep" ELSE "end") /\ UNCHANGED <<phase,childRan>>
Main ==
        /\ ev # <<>> /\ ev'=Tail(ev)
        /\ IF Head(ev)="P" THEN pc'=(IF pc="end" THEN "new" ELSE pc) /\ (pc="end") /\ UNCHANGED <<phase,childRan>>
           ELSE childRan'=(childRan\/phase="succeeded") /\ UNCHANGED <<phase,pc>>
NewRun == pc="new" /\ phase'="running" /\ pc'="run" /\ UNCHANGED <<ev,childRan>>
Next == Succeed\/Sleep\/Queue\/Main\/NewRun
Spec == Init /\ [][Next]_vars /\ WF_vars(Next) /\ WF_vars(Main) /\ WF_vars(NewRun)
ChildRuns == <>childRan
=============================================================================
