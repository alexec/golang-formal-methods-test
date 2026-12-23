---- MODULE Supersede ----
\* run.go:368-391 + task_node.go setCancel/doCancel. One task, runs 1..N requested in order.
EXTENDS Naturals
CONSTANTS N, Fixed   \* Fixed: cancel handle is created+registered by the main loop at request time
Runs == 1..N
VARIABLES req, pc, lock, ptr, cancelled
vars == <<req, pc, lock, ptr, cancelled>>
Init == req=0 /\ pc=[r \in Runs |-> "none"] /\ lock=0 /\ ptr=0 /\ cancelled={}
\* main loop: node.doCancel(); go func()
Request == /\ req<N /\ req'=req+1
           /\ cancelled' = IF ptr=0 THEN cancelled ELSE cancelled \cup {ptr}
           /\ pc'=[pc EXCEPT ![req+1]="queued"]
           /\ ptr' = (IF Fixed THEN req+1 ELSE ptr)
           /\ UNCHANGED lock
Lock(r) == pc[r]="queued" /\ lock=0 /\ lock'=r /\ pc'=[pc EXCEPT ![r]="locked"]   \* :377
           /\ UNCHANGED <<req,ptr,cancelled>>
SetCancel(r) == pc[r]="locked" /\ pc'=[pc EXCEPT ![r]="check"]                    \* :379-381
           /\ ptr' = (IF Fixed THEN ptr ELSE r)
           /\ UNCHANGED <<req,lock,cancelled>>
Start(r) == pc[r]="check" /\ r \notin cancelled /\ pc'=[pc EXCEPT ![r]="exec"]    \* :389-533
           /\ UNCHANGED <<req,lock,ptr,cancelled>>
End(r) == /\ \/ pc[r]="exec" /\ pc'=[pc EXCEPT ![r]= IF r \in cancelled THEN "cancelled" ELSE "done"]
             \/ pc[r]="check" /\ r \in cancelled /\ pc'=[pc EXCEPT ![r]="cancelled"]
          /\ lock'=0 /\ UNCHANGED <<req,ptr,cancelled>>
Next == Request \/ \E r \in Runs: Lock(r) \/ SetCancel(r) \/ Start(r) \/ End(r)
Spec == Init /\ [][Next]_vars
OnlyNewest == \A r \in Runs: pc[r]="exec" /\ r \notin cancelled => r=req
\* realistic form: run 1 was already executing when 2 and 3 were requested
Queued == ~(1 \in cancelled /\ pc[1]="cancelled" /\ pc[3]="done" /\ pc[2]="exec" /\ 2 \notin cancelled)
====
