---- MODULE Cycle ----
\* dag.go:37-76 findCycle over every graph on 3 nodes, and run.go:92-96 seeding.
EXTENDS Naturals, FiniteSets
CONSTANT Fixed
N == 1..3
VARIABLE e
Init == e \in SUBSET (N \X N)      \* <<dependency, dependent>>
Next == UNCHANGED e
Roots == {n \in N : ~\E p \in N : <<p,n>> \in e}
RECURSIVE Reach(_,_)
Reach(S,k) == IF k = 0 THEN S ELSE Reach(S \cup {b \in N : \E a \in S : <<a,b>> \in e}, k-1)
OnCycle(n) == n \in Reach({b \in N : <<n,b>> \in e}, 3)
\* DFS from the start nodes finds a back edge iff it reaches a node on a cycle
Starts == IF Fixed THEN N ELSE Roots
Found == \E n \in Reach(Starts,3) : OnCycle(n)
Cyclic == \E n \in N : OnCycle(n)
Detects == Cyclic => Found
NoFalseAlarm == Found => Cyclic
\* an accepted graph must seed at least one start event, else RunSubgraph waits for ever
AcceptedCanStart == ~Found => Roots # {}
====
