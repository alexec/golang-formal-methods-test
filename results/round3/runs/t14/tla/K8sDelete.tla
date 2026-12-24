---- MODULE K8sDelete ----
\* kubernetes.go:242-248
CONSTANT Fixed
VARIABLES pc, ctx, gone
v == <<pc,ctx,gone>>
Init == pc="loop" /\ ctx=FALSE /\ gone=FALSE
Cancel == ~ctx /\ ctx'=TRUE /\ UNCHANGED <<pc,gone>>
Gone == ~gone /\ gone'=TRUE /\ UNCHANGED <<pc,ctx>>
\* Get(ctx) returns NotFound only if ctx is live and the object is gone; with a dead ctx it returns the ctx error
Poll == pc="loop" /\ pc'=(IF ~ctx /\ gone THEN "out" ELSE IF ctx /\ Fixed THEN "out" ELSE "loop") /\ UNCHANGED <<ctx,gone>>
Next == Cancel \/ Gone \/ Poll
Spec == Init /\ [][Next]_v /\ WF_v(Poll) /\ WF_v(Cancel) /\ WF_v(Gone)
ShutdownEnds == ctx ~> pc="out"
====
