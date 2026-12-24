---- MODULE MC_SvcNeverFixed ----
EXTENDS Sched
cPar == [t \in Tasks |-> {}]
cSvc == [t \in Tasks |-> t = "s"]
cPol == [t \in Tasks |-> "Never"]
cPorts == [t \in Tasks |-> FALSE]
cProbe == [t \in Tasks |-> FALSE]
====
