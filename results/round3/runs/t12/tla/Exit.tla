---- MODULE Exit ----
\* run.go:222-342: requested jobs A (has a watch) and B, policy Never. pendingTasks never regains a task.
EXTENDS Naturals
CONSTANT Fixed
T == {"A","B"}
VARIABLES phase, pending, exit, rerun
vars == <<phase,pending,exit,rerun>>
Init == phase=[t \in T |-> "running"] /\ pending=T /\ exit=FALSE /\ rerun=0
Done(t) == ~exit /\ phase[t]="running" /\ phase'=[phase EXCEPT ![t]="succeeded"] /\ UNCHANGED <<pending,exit,rerun>>
Watch == /\ ~exit /\ rerun<1 /\ phase["A"]="succeeded" /\ phase'=[phase EXCEPT !["A"]="running"] /\ rerun'=rerun+1
         /\ pending'=(IF Fixed THEN pending \cup {"A"} ELSE pending) /\ UNCHANGED exit
Poison == /\ ~exit /\ LET p == pending \ {t \in T: phase[t]="succeeded"} IN pending'=p /\ exit'=(p={})
          /\ UNCHANGED <<phase,rerun>>
Next == (\E t \in T: Done(t)) \/ Watch \/ Poison \/ (exit /\ UNCHANGED vars)
Spec == Init /\ [][Next]_vars
\* evaluated at the step that decides "all requested tasks completed"
ExitOnlyWhenDone == exit => \A t \in T: phase[t]="succeeded"
====
