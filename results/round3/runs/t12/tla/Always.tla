---- MODULE Always ----
\* Job P, restartPolicy Always, child C. run.go:576-579: restart() (3s, sends P) runs before queueChildren().
EXTENDS Naturals, Sequences
CONSTANT Fixed
VARIABLES pc, phase, q, newRun, child
vars == <<pc,phase,q,newRun,child>>
Init == pc="run" /\ phase="running" /\ q= <<>> /\ newRun=FALSE /\ child=FALSE
Succeed == pc="run" /\ phase'="succeeded" /\ pc'=(IF Fixed THEN "queue" ELSE "backoff") /\ UNCHANGED <<q,newRun,child>>
Backoff == pc="backoff" /\ (Fixed => child) /\ q'=Append(q,"P") /\ pc'=(IF Fixed THEN "unlock" ELSE "queue") /\ UNCHANGED <<phase,newRun,child>>
Queue == pc="queue" /\ q'=Append(q,"C") /\ pc'=(IF Fixed THEN "backoff" ELSE "unlock") /\ UNCHANGED <<phase,newRun,child>>
\* node.mu released; the new run sets waiting/running
Start == pc="unlock" /\ newRun /\ newRun'=FALSE /\ pc'="run" /\ phase'="running" /\ UNCHANGED <<q,child>>
Main == /\ q # <<>> /\ q'=Tail(q) /\ UNCHANGED <<pc,phase>>
        /\ IF Head(q)="P" THEN newRun'=TRUE /\ child'=child
           ELSE child'=(child \/ phase="succeeded") /\ newRun'=newRun
Next == Succeed \/ Backoff \/ Queue \/ Start \/ Main
Spec == Init /\ [][Next]_vars /\ WF_vars(Succeed) /\ WF_vars(Backoff) /\ WF_vars(Queue) /\ WF_vars(Start) /\ WF_vars(Main)
ChildRuns == <>child
====
