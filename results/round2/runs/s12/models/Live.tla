---- MODULE Live ----
\* Liveness probe fails on a service (restartPolicy Always). run.go:455-462,489-497,533-551
CONSTANT Fixed
VARIABLES pc, phase, cancelled, restarted
vars == <<pc,phase,cancelled,restarted>>
Init == pc="run" /\ phase="running" /\ cancelled=FALSE /\ restarted=FALSE
ProbeFail == pc="run" /\ phase="running" /\ phase'="failed" /\ UNCHANGED <<pc,cancelled,restarted>>
ProbeCancel == phase="failed" /\ ~cancelled /\ cancelled'=TRUE /\ UNCHANGED <<pc,phase,restarted>>
Return == pc="run" /\ cancelled /\ pc'="end" /\ UNCHANGED cancelled
          /\ IF Fixed THEN phase'="failed" /\ restarted'=TRUE ELSE phase'="cancelled" /\ UNCHANGED restarted
Next == ProbeFail\/ProbeCancel\/Return
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
Restarts == <>restarted
====
