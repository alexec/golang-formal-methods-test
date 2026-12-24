---- MODULE PodOnce ----
\* proc/kubernetes.go processPod: logging.Load then logging.Store in one goroutine per informer event
EXTENDS Naturals, FiniteSets
CONSTANT Fixed
G == {1,2}
VARIABLES pc, flag
Init == pc=[g \in G |-> "load"] /\ flag=FALSE
Load(g) == pc[g]="load" /\ pc'=[pc EXCEPT ![g]=IF flag THEN "ret" ELSE IF Fixed THEN "tail" ELSE "store"] /\ flag'=(flag \/ Fixed)
Store(g) == pc[g]="store" /\ flag'=TRUE /\ pc'=[pc EXCEPT ![g]="tail"]
Next == \E g \in G: Load(g) \/ Store(g)
Spec == Init /\ [][Next]_<<pc,flag>>
OneTail == Cardinality({g \in G: pc[g]="tail"})<=1
====
