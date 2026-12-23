---- MODULE Supersede ----
\* One TaskNode (a service: it runs until cancelled). run.go:366-391, task_node.go:105-116.
EXTENDS Naturals
CONSTANTS N, Fixed, Fifo
VARIABLES mpc, reqs, slot, lock, pc, cancelled, lastExec
vars == <<mpc,reqs,slot,lock,pc,cancelled,lastExec>>
R == 1..N
Init == /\ mpc="idle" /\ reqs=0 /\ slot=0 /\ lock=0 /\ lastExec=0
        /\ pc=[r \in R |-> "none"] /\ cancelled=[r \in R |-> FALSE]
\* main loop, run.go:368 node.doCancel()
DoCancel == /\ mpc="idle" /\ reqs<N /\ mpc'="spawn"
            /\ cancelled' = IF slot=0 THEN cancelled ELSE [cancelled EXCEPT ![slot]=TRUE]
            /\ UNCHANGED <<reqs,slot,lock,pc,lastExec>>
\* run.go:372-374. Fixed: the main loop makes the context and stores its cancel here.
Spawn == /\ mpc="spawn" /\ mpc'="idle" /\ reqs'=reqs+1 /\ pc'=[pc EXCEPT ![reqs+1]="wait"]
         /\ slot' = IF Fixed THEN reqs+1 ELSE slot
         /\ UNCHANGED <<lock,cancelled,lastExec>>
\* run.go:377 node.mu.Lock()
Lock(r) == /\ pc[r]="wait" /\ lock=0
           /\ Fifo => \A q \in R : pc[q]="wait" => r<=q
           /\ lock'=r /\ pc'=[pc EXCEPT ![r]="locked"]
           /\ UNCHANGED <<mpc,reqs,slot,cancelled,lastExec>>
\* run.go:379-381
Install(r) == /\ pc[r]="locked" /\ pc'=[pc EXCEPT ![r]="check"]
              /\ slot' = IF Fixed THEN slot ELSE r
              /\ UNCHANGED <<mpc,reqs,lock,cancelled,lastExec>>
\* run.go:389
Check(r) == /\ pc[r]="check"
            /\ IF cancelled[r] THEN /\ pc'=[pc EXCEPT ![r]="done"] /\ lock'=0 /\ UNCHANGED lastExec
               ELSE /\ pc'=[pc EXCEPT ![r]="exec"] /\ lastExec'=r /\ UNCHANGED lock
            /\ UNCHANGED <<mpc,reqs,slot,cancelled>>
Exit(r) == /\ pc[r]="exec" /\ cancelled[r] /\ pc'=[pc EXCEPT ![r]="done"] /\ lock'=0
           /\ UNCHANGED <<mpc,reqs,slot,cancelled,lastExec>>
Go(r) == Lock(r) \/ Install(r) \/ Check(r) \/ Exit(r)
Next == DoCancel \/ Spawn \/ \E r \in R : Go(r)
Spec == Init /\ [][Next]_vars /\ WF_vars(DoCancel) /\ WF_vars(Spawn) /\ \A r \in R : WF_vars(Go(r))
\* an uncancelled executing run is the newest requested
OnlyNewest == \A r \in R : pc[r]="exec" /\ ~cancelled[r] => r=reqs
\* an older run never starts executing after a newer one
NoInversion == [][lastExec' >= lastExec]_vars
NewestRuns == <>(pc[N]="exec")
====
