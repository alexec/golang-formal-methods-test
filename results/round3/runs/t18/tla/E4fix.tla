---- MODULE E4fix ----
EXTENDS Engine
cTasks == {"A"}
cParents == [t \in cTasks |-> {}]
cChildren == [t \in cTasks |-> <<>>]
cTyp == [t \in cTasks |-> "Service"]
cPorts == [t \in cTasks |-> FALSE]
cRProbe == [t \in cTasks |-> FALSE]
cLProbe == [t \in cTasks |-> TRUE]
cPolicy == [t \in cTasks |-> "Always"]
cSema == [t \in cTasks |-> FALSE]
cOut == [t \in cTasks |-> {}]
cPOut == [t \in cTasks |-> {"fail"}]
cEdits == [t \in cTasks |-> 0]
cFix == {"probeRestart"}
cReq == {"A"}
====
