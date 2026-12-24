---- MODULE E6fix ----
EXTENDS Engine
cTasks == {"A"}
cParents == [t \in cTasks |-> {}]
cChildren == [t \in cTasks |-> <<>>]
cTyp == [t \in cTasks |-> "Job"]
cPorts == [t \in cTasks |-> FALSE]
cRProbe == [t \in cTasks |-> FALSE]
cLProbe == [t \in cTasks |-> FALSE]
cPolicy == [t \in cTasks |-> "Never"]
cSema == [t \in cTasks |-> TRUE]
cOut == [t \in cTasks |-> {"ok"}]
cPOut == [t \in cTasks |-> {}]
cEdits == [t \in cTasks |-> 1]
cFix == {"semCancel"}
cReq == {"A"}
====
