---- MODULE StallFixed ----
EXTENDS Sched
cT == {"A","B","C"}
cP == [A|-><<>>,B|-><<>>,C|-><<"A","B">>]
cC == [A|-><<"C">>,B|-><<"C">>,C|-><<>>]
cTy == [A|->"job",B|->"service",C|->"job"]
cPo == [A|->"Never",B|->"Always",C|->"Never"]
cHp == [A|->FALSE,B|->TRUE,C|->FALSE]
cR == [A|->FALSE,B|->TRUE,C|->FALSE]
cL == [t \in cT |-> FALSE]
cS == [t \in cT |-> FALSE]
cO == [A|->{"ok"},B|->{},C|->{"ok"}]
cLf == [t \in cT |-> FALSE]
cRq == {"C"}
cW == [t \in cT |-> 0]
cSt == [A|->0,B|->1,C|->0]
cF == {"stall"}
====
