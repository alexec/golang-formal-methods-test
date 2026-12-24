------------------------------ MODULE K8sDelete ------------------------------
\* kubernetes.go:242-248. After ctx is cancelled, Get returns a context error, never NotFound.
CONSTANT Fix
VARIABLES ctx, obj, loop
vars == <<ctx,obj,loop>>
Init == ctx=FALSE /\ obj="deleting" /\ loop=TRUE
Interrupt == ~ctx /\ ctx'=TRUE /\ UNCHANGED <<obj,loop>>
Gone == obj="deleting" /\ obj'="gone" /\ UNCHANGED <<ctx,loop>>
Get == /\ loop /\ loop'=(IF ctx THEN ~Fix ELSE obj#"gone") /\ UNCHANGED <<ctx,obj>>
Next == Interrupt\/Gone\/Get
Spec == Init /\ [][Next]_vars /\ WF_vars(Get) /\ WF_vars(Gone)
ShutdownEnds == ctx ~> ~loop
=============================================================================
