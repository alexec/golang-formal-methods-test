---- MODULE K8sOnce ----
(* kubernetes.go:306-311 (logs) and 346-351 (ports): Load, then Store, then deferred Delete *)
EXTENDS Naturals, FiniteSets
CONSTANTS Fix
G == {1,2}
VARIABLES pc, key
v == <<pc,key>>
Init == pc=[g \in G|->"load"] /\ key=FALSE
Load(g) == /\ pc[g]="load"
           /\ IF key THEN pc'=[pc EXCEPT ![g]="end"] /\ UNCHANGED key
              ELSE IF Fix THEN pc'=[pc EXCEPT ![g]="active"] /\ key'=TRUE
              ELSE pc'=[pc EXCEPT ![g]="store"] /\ UNCHANGED key
Store(g) == pc[g]="store" /\ pc'=[pc EXCEPT ![g]="active"] /\ key'=TRUE
Done(g) == pc[g]="active" /\ pc'=[pc EXCEPT ![g]="end"] /\ key'=FALSE
Next == \E g \in G: Load(g) \/ Store(g) \/ Done(g)
Spec == Init /\ [][Next]_v
OneActive == Cardinality({g \in G: pc[g]="active"}) <= 1
====
