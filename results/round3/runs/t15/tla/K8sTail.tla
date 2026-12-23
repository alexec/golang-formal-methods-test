------------------------------- MODULE K8sTail -------------------------------
\* kubernetes.go:305-311 (and 345-351): Load then Store by two goroutines of two pod events.
EXTENDS Naturals, FiniteSets
CONSTANT Fix
G == {1,2}
VARIABLES key, pc
vars == <<key,pc>>
Init == key=FALSE /\ pc=[g \in G|->"load"]
Load(g) == pc[g]="load" /\ (IF key THEN pc'=[pc EXCEPT ![g]="ret"] /\ UNCHANGED key
           ELSE IF Fix THEN key'=TRUE /\ pc'=[pc EXCEPT ![g]="tail"]
           ELSE pc'=[pc EXCEPT ![g]="store"] /\ UNCHANGED key)
Store(g) == pc[g]="store" /\ key'=TRUE /\ pc'=[pc EXCEPT ![g]="tail"]
Next == \E g \in G: Load(g)\/Store(g)
Spec == Init /\ [][Next]_vars
OneTail == Cardinality({g \in G: pc[g]="tail"})<=1
=============================================================================
