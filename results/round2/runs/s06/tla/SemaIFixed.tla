---- MODULE SemaIFixed ----
EXTENDS Sched
cT == {"A","B"}
cP == [A|-><<>>,B|-><<>>]
cC == [A|-><<>>,B|-><<>>]
cTy == [t \in cT |-> "job"]
cPo == [t \in cT |-> "Never"]
cHp == [t \in cT |-> FALSE]
cR == [t \in cT |-> FALSE]
cL == [t \in cT |-> FALSE]
cS == [t \in cT |-> TRUE]
cO == [t \in cT |-> {"ok"}]
cLf == [t \in cT |-> FALSE]
cRq == {"A","B"}
cW == [t \in cT |-> 0]
cSt == [t \in cT |-> 0]
cF == {"sema"}
====
