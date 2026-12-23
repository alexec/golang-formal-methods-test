---- MODULE MC_ProbeRestartFixed ----
EXTENDS Sched
cPar == [t \in Tasks |-> {}]
cSvc == [t \in Tasks |-> t = "s"]
cPol == [t \in Tasks |-> IF t = "s" THEN "Always" ELSE "Never"]
cPorts == [t \in Tasks |-> t = "s"]
cProbe == [t \in Tasks |-> t = "s"]
====
