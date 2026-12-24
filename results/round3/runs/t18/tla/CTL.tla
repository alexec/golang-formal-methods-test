---- MODULE CTL ----
EXTENDS Engine
cTasks == {"A","C"}
cParents == [t \in cTasks |-> IF t="C" THEN {"A"} ELSE {}]
cChildren == [t \in cTasks |-> IF t="A" THEN <<"C">> ELSE <<>>]
cTyp == [A |-> "Job", C |-> "Job"]
cPorts == [A |-> FALSE, C |-> FALSE]
cRProbe == [A |-> FALSE, C |-> FALSE]
cLProbe == [A |-> FALSE, C |-> FALSE]
cPolicy == [A |-> "Never", C |-> "Never"]
cSema == [A |-> FALSE, C |-> FALSE]
cOut == [A |-> {"ok"}, C |-> {"ok"}]
cPOut == [A |-> {}, C |-> {}]
cEdits == [A |-> 0, C |-> 0]
cFix == {}
cReq == {"C"}
====
