---- MODULE NoPortsFixed ----
EXTENDS Sched
cT == {"S","C"}
cP == [S|-><<>>,C|-><<"S">>]
cC == [S|-><<"C">>,C|-><<>>]
cTy == [S|->"service",C|->"job"]
cPo == [S|->"Always",C|->"Never"]
cHp == [t \in cT |-> FALSE]
cR == [S|->TRUE,C|->FALSE]
cL == [t \in cT |-> FALSE]
cS == [t \in cT |-> FALSE]
cO == [S|->{},C|->{"ok"}]
cLf == [t \in cT |-> FALSE]
cRq == {"C"}
cW == [t \in cT |-> 0]
cSt == [t \in cT |-> 0]
cF == {"noports"}
====
