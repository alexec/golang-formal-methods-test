---- MODULE ProbeFail ----
\* run.go:455-475, 489-497, 533-550. Service, restartPolicy Always; liveness (or readiness) fails once.
EXTENDS Naturals
CONSTANT Fixed   \* Fixed: probe failure takes the failed/restart path
VARIABLES pc, phase, runs, ctxDone, probeFailed
vars == <<pc, phase, runs, ctxDone, probeFailed>>
Init == pc="exec" /\ phase="running" /\ runs=1 /\ ctxDone=FALSE /\ probeFailed=FALSE
Fail == pc="exec" /\ ~probeFailed /\ probeFailed'=TRUE /\ phase'="failed" /\ ctxDone'=TRUE /\ UNCHANGED <<pc,runs>>
Return == /\ pc="exec" /\ ctxDone                         \* p.Run returns because of cancel
          /\ IF Fixed THEN pc'="restart" /\ UNCHANGED phase ELSE pc'="end" /\ phase'="cancelled"
          /\ UNCHANGED <<runs,ctxDone,probeFailed>>
Restart == pc="restart" /\ pc'="exec" /\ runs'=runs+1 /\ phase'="running" /\ ctxDone'=FALSE /\ UNCHANGED probeFailed
Next == Fail \/ Return \/ Restart
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
Restarted == probeFailed ~> runs=2
====
