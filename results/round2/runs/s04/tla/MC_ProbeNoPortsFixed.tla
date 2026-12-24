---- MODULE MC_ProbeNoPortsFixed ----
EXTENDS Sched
cPar == [t \in Tasks |-> IF t = "c" THEN {"s"} ELSE {}]
cSvc == [t \in Tasks |-> t = "s"]
cPol == [t \in Tasks |-> IF t = "s" THEN "Always" ELSE "Never"]
cPorts == [t \in Tasks |-> FALSE]
cProbe == [t \in Tasks |-> t = "s"]
====
