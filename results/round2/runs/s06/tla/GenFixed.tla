---- MODULE GenFixed ----
EXTENDS Sched
cT == {"A","B","C"}
cP == [A|-><<>>,B|-><<>>,C|-><<"A","B">>]
cC == [A|-><<"C">>,B|-><<"C">>,C|-><<>>]
cTy == [t \in cT |-> "job"]
cPo == [t \in cT |-> "Never"]
cHp == [t \in cT |-> FALSE]
cR == [t \in cT |-> FALSE]
cL == [t \in cT |-> FALSE]
cS == [t \in cT |-> FALSE]
cO == [t \in cT |-> {"ok"}]
cLf == [t \in cT |-> FALSE]
cRq == {"C"}
cW == [t \in cT |-> 0]
cSt == [t \in cT |-> 0]
cF == {"blocked","gen"}
====
