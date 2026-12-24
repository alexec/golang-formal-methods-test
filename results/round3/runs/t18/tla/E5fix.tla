---- MODULE E5fix ----
EXTENDS Engine
cTasks == {"A"}
cParents == [t \in cTasks |-> {}]
cChildren == [t \in cTasks |-> <<>>]
cTyp == [t \in cTasks |-> "Service"]
cPorts == [t \in cTasks |-> TRUE]
cRProbe == [t \in cTasks |-> FALSE]
cLProbe == [t \in cTasks |-> FALSE]
cPolicy == [t \in cTasks |-> "Never"]
cSema == [t \in cTasks |-> FALSE]
cOut == [t \in cTasks |-> {}]
cPOut == [t \in cTasks |-> {"fail"}]
cEdits == [t \in cTasks |-> 0]
cFix == {"probeRestart"}
cReq == {"A"}
====
