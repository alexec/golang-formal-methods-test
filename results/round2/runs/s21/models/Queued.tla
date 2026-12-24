---- MODULE Queued ----
\* Two events for job T arrive before the first run installs its cancel. run.go:366-391.
EXTENDS Naturals
CONSTANT Fixed   \* TRUE: the main loop installs the cancel func before it starts the goroutine
R == 1..2
VARIABLES n, st, cancelled, target, full
vars == <<n,st,cancelled,target,full>>
Init == n = 0 /\ st = [r \in R |-> "none"] /\ cancelled = {} /\ target = 0 /\ full = 0
Dispatch ==
  /\ n < 2 /\ (n = 1 => st[1] = "queued") /\ n' = n+1 /\ st' = [st EXCEPT ![n+1] = "queued"]
  /\ cancelled' = cancelled \cup ({target} \ {0}) /\ target' = (IF Fixed THEN n+1 ELSE target) /\ UNCHANGED full
Lock(r) ==
  /\ st[r] = "queued" /\ \A s \in R : st[s] # "exec" /\ st' = [st EXCEPT ![r] = IF r \in cancelled THEN "done" ELSE "exec"]
  /\ target' = (IF Fixed THEN target ELSE r) /\ UNCHANGED <<n,cancelled,full>>
Finish(r) == st[r] = "exec" /\ st' = [st EXCEPT ![r] = "done"] /\ full' = (IF r \in cancelled THEN full ELSE full+1) /\ UNCHANGED <<n,cancelled,target>>
Next == Dispatch \/ \E r \in R : Lock(r) \/ Finish(r)
Spec == Init /\ [][Next]_vars
SupersededRunDoesNotComplete == full <= 1
====
