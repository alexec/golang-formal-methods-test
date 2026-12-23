---- MODULE E8fix ----
EXTENDS Engine
cTasks == {"A","B","C"}
cParents == [t \in cTasks |-> IF t="C" THEN {"A","B"} ELSE {}]
cChildren == [t \in cTasks |-> IF t="C" THEN <<>> ELSE <<"C">>]
cTyp == [A |-> "Job", B |-> "Service", C |-> "Service"]
cPorts == [A |-> FALSE, B |-> TRUE, C |-> FALSE]
cRProbe == [t \in cTasks |-> FALSE]
cLProbe == [t \in cTasks |-> FALSE]
cPolicy == [A |-> "Never", B |-> "Always", C |-> "Always"]
cSema == [t \in cTasks |-> FALSE]
cOut == [A |-> {"ok"}, B |-> {}, C |-> {}]
cPOut == [A |-> {}, B |-> {"ok"}, C |-> {}]
cEdits == [A |-> 0, B |-> 0, C |-> 0]
cFix == {"stall"}
cReq == {"C"}
====
