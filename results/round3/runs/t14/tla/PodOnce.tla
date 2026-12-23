---- MODULE PodOnce ----
\* kubernetes.go:301-311, 344-351
EXTENDS Naturals, FiniteSets
CONSTANT Fixed
G == {1,2}
VARIABLES pc, mark
v == <<pc,mark>>
Init == pc=[g \in G|->"load"] /\ mark=FALSE
Load(g) == pc[g]="load" /\ pc'=[pc EXCEPT ![g]=IF mark THEN "ret" ELSE IF Fixed THEN "active" ELSE "store"] /\ mark'=(mark \/ (Fixed /\ ~mark))
Store(g) == pc[g]="store" /\ mark'=TRUE /\ pc'=[pc EXCEPT ![g]="active"]
Next == \E g \in G : Load(g) \/ Store(g)
Spec == Init /\ [][Next]_v
OneTail == Cardinality({g \in G : pc[g]="active"})<=1
====
