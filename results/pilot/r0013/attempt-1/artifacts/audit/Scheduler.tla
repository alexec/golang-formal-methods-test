------------------------------ MODULE Scheduler ------------------------------
EXTENDS Naturals, TLC

Parent == "Parent"
Child == "Child"

VARIABLES phase, gen, dispatched, successes, timer

vars == <<phase, gen, dispatched, successes, timer>>

Init ==
  /\ phase = [Parent |-> "pending", Child |-> "pending"]
  /\ gen = [Parent |-> 0, Child |-> 0]
  /\ dispatched = {}
  /\ successes = [Parent |-> 0, Child |-> 0]
  /\ timer = [Parent |-> FALSE, Child |-> FALSE]

StartParent ==
  /\ phase[Parent] = "pending"
  /\ phase' = [phase EXCEPT ![Parent] = "running"]
  /\ UNCHANGED <<gen, dispatched, successes, timer>>

ParentSucceeds ==
  /\ phase[Parent] = "running"
  /\ phase' = [phase EXCEPT ![Parent] = "succeeded"]
  /\ gen' = [gen EXCEPT ![Parent] = gen[Parent] + 1]
  /\ dispatched' = dispatched \cup {Child}
  /\ successes' = [successes EXCEPT ![Parent] = successes[Parent] + 1]
  /\ UNCHANGED timer

StartChild ==
  /\ Child \in dispatched
  /\ phase[Child] = "pending"
  /\ phase' = [phase EXCEPT ![Child] = "running"]
  /\ dispatched' = dispatched \ {Child}
  /\ UNCHANGED <<gen, successes, timer>>

ChildSucceeds ==
  /\ phase[Child] = "running"
  /\ phase' = [phase EXCEPT ![Child] = "succeeded"]
  /\ successes' = [successes EXCEPT ![Child] = successes[Child] + 1]
  /\ UNCHANGED <<gen, dispatched, timer>>

StallChild ==
  /\ phase[Child] \in {"starting", "running"}
  /\ phase' = [phase EXCEPT ![Child] = "stalled"]
  /\ UNCHANGED <<gen, dispatched, successes, timer>>

Next == StartParent \/ ParentSucceeds \/ StartChild \/ ChildSucceeds \/ StallChild
Spec == Init /\ [][Next]_vars

AtMostOnce == \A t \in {Parent, Child}: successes[t] <= 1
TerminalNeverStalled == phase[Child] = "succeeded" => phase[Child] # "stalled"

=============================================================================
