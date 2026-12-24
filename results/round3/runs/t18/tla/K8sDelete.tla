------------------------------- MODULE K8sDelete -------------------------------
(* proc/kubernetes.go:242-248 wait-for-deletion loop, with the ctx of the run.
   A cancelled ctx makes every Get return a context error, never NotFound. *)
CONSTANT Fixed
VARIABLES ctx, obj, pc
vars == <<ctx,obj,pc>>
Init == ctx="live" /\ obj="terminating" /\ pc="get"
Cancel == ctx="live" /\ ctx'="cancelled" /\ UNCHANGED <<obj,pc>>
Gone == obj="terminating" /\ obj'="gone" /\ UNCHANGED <<ctx,pc>>
Get == /\ pc="get" /\ pc' = (IF ctx="live" /\ obj="gone" THEN "create"
                             ELSE IF Fixed /\ ctx="cancelled" THEN "return" ELSE "sleep")
       /\ UNCHANGED <<ctx,obj>>
Sleep == pc="sleep" /\ pc'="get" /\ UNCHANGED <<ctx,obj>>
Next == Cancel \/ Gone \/ Get \/ Sleep
Spec == Init /\ [][Next]_vars /\ WF_vars(Gone) /\ WF_vars(Get) /\ WF_vars(Sleep)
Leaves == <>(pc \in {"create","return"})
=============================================================================
