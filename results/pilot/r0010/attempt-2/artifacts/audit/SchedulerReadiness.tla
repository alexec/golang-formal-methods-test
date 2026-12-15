---- MODULE SchedulerReadiness ----
EXTENDS Naturals

CONSTANTS Parent, Child
VARIABLES phase, ready

vars == <<phase, ready>>

Init == phase = [Parent |-> "starting", Child |-> "pending"] /\ ready = FALSE

(* The implementation's no-port branch queues children without consulting
   an explicitly configured readiness probe. *)
BugQueue == phase' = [phase EXCEPT ![Child] = "running"] /\ ready' = ready

(* The required behavior: a dependent remains pending until readiness. *)
ReadyQueue == ready' = TRUE /\ phase' = [phase EXCEPT ![Parent] = "running", ![Child] = "running"]

Next == BugQueue \/ ReadyQueue

Spec == Init /\ [][Next]_vars

ChildWaitsForReady == phase[Child] = "pending" \/ ready

THEOREM Spec => []ChildWaitsForReady
====
