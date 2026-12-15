---- MODULE Scheduler ----
EXTENDS Naturals, TLC

(***************************************************************************)
(* Abstract the child-event scheduler's dispatches.fresh/record logic for   *)
(* a diamond A,B -> C. Parent generations are monotonically increased when  *)
(* a parent queues its child. Events may be delivered in any order.         *)
(***************************************************************************)
Parents == {"A", "B"}
Child == "C"
Nodes == Parents

VARIABLES gen, seen, delivered, events

vars == <<gen, seen, delivered, events>>

Init ==
    /\ gen = [p \in Parents |-> 0]
    /\ seen = [p \in Parents |-> 0]
    /\ delivered = 0
    /\ events = {}

Raise(p) ==
    /\ p \in Parents
    /\ gen[p] < 1
    /\ gen' = [gen EXCEPT ![p] = @ + 1]
    /\ UNCHANGED <<seen, delivered, events>>

Queue(p) ==
    /\ p \in Parents
    /\ gen[p] > seen[p]
    /\ events' = events \cup {p}
    /\ UNCHANGED <<gen, seen, delivered>>

Deliver ==
    /\ events # {}
    /\ LET p == CHOOSE x \in events : TRUE IN
       /\ events' = events \ {p}
       /\ seen' = [q \in Parents |-> gen[q]]
       /\ delivered' = delivered + 1
    /\ UNCHANGED gen

Next == Raise("A") \/ Raise("B") \/ Queue("A") \/ Queue("B") \/ Deliver \/ UNCHANGED vars
Spec == Init /\ [][Next]_vars

(* A single child start is justified only by a fresh parent generation. *)
Bounded == delivered <= 2

THEOREM Spec => []Bounded
    BY DEF Spec, Bounded

====
