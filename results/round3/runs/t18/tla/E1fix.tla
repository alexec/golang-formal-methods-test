---- MODULE E1fix ----
EXTENDS Engine
cTasks == {"A","B","C"}
cParents == [t \in cTasks |-> IF t="C" THEN {"A","B"} ELSE {}]
cChildren == [t \in cTasks |-> IF t="C" THEN <<>> ELSE <<"C">>]
cTyp == [A |-> "Job", B |-> "Job", C |-> "Service"]
cPorts == [A |-> FALSE, B |-> FALSE, C |-> FALSE]
cRProbe == [t \in cTasks |-> FALSE]
cLProbe == [t \in cTasks |-> FALSE]
cPolicy == [A |-> "Never", B |-> "Never", C |-> "Always"]
cSema == [t \in cTasks |-> FALSE]
cOut == [A |-> {"ok"}, B |-> {"ok"}, C |-> {}]
cPOut == [A |-> {}, B |-> {}, C |-> {}]
cEdits == [A |-> 1, B |-> 1, C |-> 0]
cFix == {"gens","quietEdits"}
cReq == {"C"}
====
