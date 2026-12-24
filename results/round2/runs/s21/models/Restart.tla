---- MODULE Restart ----
\* Job P with restartPolicy Always, child C. run.go:552-556, 489-497.
EXTENDS Naturals, Sequences
CONSTANT Fixed     \* TRUE: queueChildren before restart
VARIABLES pc, phase, q, pending, childRuns, slept
vars == <<pc,phase,q,pending,childRuns,slept>>
Init == pc = "run" /\ phase = "running" /\ q = <<>> /\ pending = FALSE /\ childRuns = 0 /\ slept = FALSE
Succeed == pc = "run" /\ phase' = "succeeded" /\ pc' = (IF Fixed THEN "queue" ELSE "sleep") /\ slept' = FALSE /\ UNCHANGED <<q,pending,childRuns>>
Queue == pc = "queue" /\ q' = Append(q,"C") /\ pc' = (IF Fixed THEN "sleep" ELSE "unlock") /\ UNCHANGED <<phase,pending,childRuns,slept>>
\* the 3 s timer: the main loop drains its queue long before it fires
Sleep == pc = "sleep" /\ q = <<>> /\ slept' = TRUE /\ q' = Append(q,"P") /\ pc' = (IF Fixed THEN "unlock" ELSE "queue") /\ UNCHANGED <<phase,pending,childRuns>>
\* mutex released; the queued next run takes it and sets "waiting" (413)
NextRun == pc = "unlock" /\ pending /\ pending' = FALSE /\ phase' = "waiting" /\ pc' = "start" /\ UNCHANGED <<q,childRuns,slept>>
Start == pc = "start" /\ phase' = "running" /\ pc' = "run" /\ UNCHANGED <<q,pending,childRuns,slept>>
Main ==
  /\ q # <<>> /\ q' = Tail(q)
  /\ IF Head(q) = "P" THEN pending' = TRUE /\ UNCHANGED childRuns
     ELSE childRuns' = (IF phase = "succeeded" /\ childRuns < 1 THEN 1 ELSE childRuns) /\ UNCHANGED pending
  /\ UNCHANGED <<pc,phase,slept>>
Next == Succeed \/ Queue \/ Sleep \/ NextRun \/ Start \/ Main
Spec == Init /\ [][Next]_vars /\ WF_vars(Succeed) /\ WF_vars(Queue) /\ WF_vars(Sleep) /\ WF_vars(NextRun) /\ WF_vars(Start) /\ WF_vars(Main)
\* the child is started before the parent's next run is requested
ChildBeforeRestart == (slept /\ q # <<>>) => childRuns = 1
ChildEventuallyRuns == <>(childRuns = 1)
====
