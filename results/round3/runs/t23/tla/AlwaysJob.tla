---- MODULE AlwaysJob ----
\* Job A (restartPolicy Always) with a child C. run.go:558-574 calls restart() before queueChildren().
EXTENDS Naturals, Sequences
CONSTANT ChildrenFirst  \* control
VARIABLES pc, phase, q, dispatched, started
vars == <<pc, phase, q, dispatched, started>>
Init == pc = "wait" /\ phase = "pending" /\ q = <<>> /\ dispatched = TRUE /\ started = FALSE
A == \/ pc = "wait" /\ dispatched /\ pc' = "run" /\ phase' = "waiting" /\ dispatched' = FALSE /\ UNCHANGED <<q, started>>
     \/ pc = "run" /\ pc' = "e1" /\ phase' = "succeeded" /\ UNCHANGED <<q, dispatched, started>>
     \/ pc = "e1" /\ Len(q) < 3 /\ pc' = "e2" /\ q' = Append(q, IF ChildrenFirst THEN "C" ELSE "A") /\ UNCHANGED <<phase, dispatched, started>>
     \/ pc = "e2" /\ Len(q) < 3 /\ pc' = "wait" /\ q' = Append(q, IF ChildrenFirst THEN "A" ELSE "C") /\ UNCHANGED <<phase, dispatched, started>>
Main == /\ q # <<>> /\ q' = Tail(q)
        /\ dispatched' = (dispatched \/ Head(q) = "A")
        /\ started' = (started \/ (Head(q) = "C" /\ phase = "succeeded"))
        /\ UNCHANGED <<pc, phase>>
Next == A \/ Main
Spec == Init /\ [][Next]_vars /\ WF_vars(A) /\ WF_vars(Main)
ChildStarts == <>started
\* the 3 s wait lies between e1 and the child event: the restart event is queued first
ChildBeforeRestart == ~(~started /\ pc = "e2" /\ q # <<>> /\ q[Len(q)] = "A")
====
