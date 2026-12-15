---- MODULE SchedulerAudit ----
EXTENDS Naturals, Sequences

CONSTANT Parents
ASSUME Parents = {"A", "B"}

VARIABLES gens, seen, started, runs, queue
vars == <<gens, seen, started, runs, queue>>

Init ==
    /\ gens = [p \in Parents |-> 0]
    /\ seen = [p \in Parents |-> 0]
    /\ started = FALSE
    /\ runs = 0
    /\ queue = << >>

ParentDone(p) ==
    /\ p \in Parents
    /\ gens' = [gens EXCEPT ![p] = @ + 1]
    /\ seen' = seen
    /\ started' = started
    /\ runs' = runs
    /\ queue' = Append(queue, p)

Start ==
    /\ Len(queue) > 0
    /\ LET event == gens
           fresh == ~started \/ \E p \in Parents : event[p] > seen[p]
       IN /\ fresh
          /\ gens' = gens
          /\ seen' = event
          /\ started' = TRUE
          /\ runs' = runs + 1
          /\ queue' = Tail(queue)

Next == (\E p \in Parents : ParentDone(p)) \/ Start

NoDuplicateJob == runs <= 1

Spec == Init /\ [][Next]_vars

====
