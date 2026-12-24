---- MODULE MC_DoubleRunFixed ----
EXTENDS Sched
cPar == [t \in Tasks |-> IF t = "c" THEN {"a","b"} ELSE {}]
cSvc == [t \in Tasks |-> FALSE]
cPol == [t \in Tasks |-> "Never"]
cPorts == [t \in Tasks |-> FALSE]
cProbe == [t \in Tasks |-> FALSE]
====
