---- MODULE E9fix ----
EXTENDS Engine
cTasks == {"A"}
cParents == [t \in cTasks |-> {}]
cChildren == [t \in cTasks |-> <<>>]
cTyp == [t \in cTasks |-> "Service"]
cPorts == [t \in cTasks |-> TRUE]
cRProbe == [t \in cTasks |-> FALSE]
cLProbe == [t \in cTasks |-> FALSE]
cPolicy == [t \in cTasks |-> "OnFailure"]
cSema == [t \in cTasks |-> FALSE]
cOut == [t \in cTasks |-> {}]
cPOut == [t \in cTasks |-> {"ok"}]
cEdits == [t \in cTasks |-> 0]
cFix == {"svcExit"}
cReq == {"A"}
====
