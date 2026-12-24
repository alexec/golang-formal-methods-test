---- MODULE MC_StallBlockedNoStall ----
EXTENDS Sched
cPar == [t \in Tasks |-> IF t = "c" THEN {"s","j"} ELSE {}]
cSvc == [t \in Tasks |-> t = "s"]
cPol == [t \in Tasks |-> IF t = "s" THEN "Always" ELSE "Never"]
cPorts == [t \in Tasks |-> t = "s"]
cProbe == [t \in Tasks |-> t = "s"]
====
