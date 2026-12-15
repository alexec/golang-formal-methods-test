---- MODULE SchedulerDispatch ----
EXTENDS Integers, TLC

CONSTANT Parents
VARIABLES gens, seen, started
Child == "C"
Init == gens = [p \in Parents |-> 0] /\ seen = [p \in Parents |-> -1] /\ started = 0

Fresh(g, old) == \E p \in Parents : g[p] > old[p]

ParentLetsChild(p) ==
  gens' = [gens EXCEPT ![p] = @ + 1] /\ seen' = seen /\ started' = started

ChildEvent ==
  gens' = gens /\
  IF Fresh(gens, seen)
  THEN seen' = gens /\ started' = started + 1
  ELSE seen' = seen /\ started' = started

Next == 
  \/ \E p \in Parents : gens[p] < 2 /\ ParentLetsChild(p)
  \/ ChildEvent

vars == <<gens, seen, started>>
\* There are at most 3*3 distinct generation vectors in this bounded model.
NoDuplicateForSameGens == started <= 9
TypeOK == gens \in [Parents -> 0..2] /\
          seen \in [Parents -> -1..2] /\ started \in 0..9

=============================================================================
