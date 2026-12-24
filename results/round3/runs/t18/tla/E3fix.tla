---- MODULE E3fix ----
EXTENDS Engine
cTasks == {"A","C"}
cParents == [t \in cTasks |-> IF t="C" THEN {"A"} ELSE {}]
cChildren == [t \in cTasks |-> IF t="A" THEN <<"C">> ELSE <<>>]
cTyp == [A |-> "Job", C |-> "Service"]
cPorts == [A |-> FALSE, C |-> FALSE]
cRProbe == [A |-> FALSE, C |-> FALSE]
cLProbe == [A |-> FALSE, C |-> FALSE]
cPolicy == [A |-> "Always", C |-> "Always"]
cSema == [A |-> FALSE, C |-> FALSE]
cOut == [A |-> {"ok"}, C |-> {}]
cPOut == [A |-> {}, C |-> {}]
cEdits == [A |-> 0, C |-> 0]
cFix == {"queueFirst"}
cReq == {"C"}
====
