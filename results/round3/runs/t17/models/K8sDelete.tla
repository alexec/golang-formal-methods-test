---- MODULE K8sDelete ----
\* proc/kubernetes.go wait-for-delete loop; Get with a cancelled ctx returns "canceled", not NotFound
CONSTANT Fixed
VARIABLES ctx, pc
Init == ctx=FALSE /\ pc="loop"
Cancel == ~ctx /\ ctx'=TRUE /\ UNCHANGED pc
Poll == /\ pc="loop" /\ UNCHANGED ctx
        /\ \E r \in (IF ctx THEN {"canceled"} ELSE {"found","notfound"}):
             pc'=IF r="notfound" \/ (Fixed /\ r="canceled") THEN "exit" ELSE "loop"
Next == Cancel \/ Poll
Spec == Init /\ [][Next]_<<ctx,pc>> /\ WF_<<ctx,pc>>(Poll)
Stops == ctx ~> pc="exit"
====
