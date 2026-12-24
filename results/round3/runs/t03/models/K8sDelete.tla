---- MODULE K8sDelete ----
(* kubernetes.go:242-248: loop until Get says NotFound; a cancelled ctx gives another error *)
CONSTANTS Fix
VARIABLES obj, ctx, loop
v == <<obj,ctx,loop>>
Init == obj="terminating" /\ ctx="live" /\ loop="polling"
Gone == obj="terminating" /\ obj'="gone" /\ UNCHANGED <<ctx,loop>>
Cancel == ctx="live" /\ ctx'="done" /\ UNCHANGED <<obj,loop>>
Poll == /\ loop="polling"
        /\ loop'=IF ctx="done" THEN (IF Fix THEN "returned" ELSE "polling")
                 ELSE IF obj="gone" THEN "returned" ELSE "polling"
        /\ UNCHANGED <<obj,ctx>>
Next == Gone \/ Cancel \/ Poll
Spec == Init /\ [][Next]_v /\ WF_v(Poll)
ShutdownEnds == (ctx="done") ~> (loop="returned")
====
