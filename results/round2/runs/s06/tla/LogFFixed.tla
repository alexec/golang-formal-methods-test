---- MODULE LogFFixed ----
EXTENDS Sched
cT == {"S"}
cP == [S|-><<>>]
cC == [S|-><<>>]
cTy == [t \in cT |-> "service"]
cPo == [t \in cT |-> "Always"]
cHp == [t \in cT |-> TRUE]
cR == [t \in cT |-> TRUE]
cL == [t \in cT |-> FALSE]
cS == [t \in cT |-> FALSE]
cO == [t \in cT |-> {}]
cLf == [t \in cT |-> TRUE]
cRq == {"S"}
cW == [t \in cT |-> 0]
cSt == [t \in cT |-> 0]
cF == {"logfail"}
====
