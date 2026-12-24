---- MODULE MC_PendingRunFixed ----
EXTENDS Sched
cPar == [t \in Tasks |-> {}]
cSvc == [t \in Tasks |-> FALSE]
cPol == [t \in Tasks |-> "Never"]
cPorts == [t \in Tasks |-> FALSE]
cProbe == [t \in Tasks |-> FALSE]
====
