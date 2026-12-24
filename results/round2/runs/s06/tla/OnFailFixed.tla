---- MODULE OnFailFixed ----
EXTENDS Sched
cT == {"S"}
cP == [S|-><<>>]
cC == [S|-><<>>]
cTy == [t \in cT |-> "job"]
cPo == [t \in cT |-> "OnFailure"]
cHp == [t \in cT |-> FALSE]
cR == [t \in cT |-> FALSE]
cL == [t \in cT |-> FALSE]
cS == [t \in cT |-> FALSE]
cO == [t \in cT |-> {"fail","ok"}]
cLf == [t \in cT |-> FALSE]
cRq == {"S"}
cW == [t \in cT |-> 0]
cSt == [t \in cT |-> 0]
cF == {"onfailure"}
====
