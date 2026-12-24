---- MODULE Reduction ----
\* run.go:87-92, dag.go:80 (edge removal), run.go:352-378 (blocked check), run.go:155-184 (watch events)
EXTENDS Naturals, Sequences, FiniteSets
CONSTANT Fixed
N == {"a","b","c"}
Declared == {<<"a","b">>,<<"b","c">>,<<"a","c">>}
Par(E,n) == {p \in N : <<p,n>> \in E}
RECURSIVE Anc(_)
Anc(n) == {n} \cup UNION {Anc(p) : p \in Par(Declared,n)}
Implied(f,t) == \E p \in Par(Declared,t) : p # f /\ f \in Anc(p)
Edges == IF Fixed THEN Declared ELSE {e \in Declared : ~Implied(e[1],e[2])}
VARIABLES phase, ev, watches, bad
v == <<phase,ev,watches,bad>>
Init == phase=[n \in N |-> "pending"] /\ ev= <<"a">> /\ watches=2 /\ bad=FALSE
Watch(n) == watches>0 /\ watches'=watches-1 /\ ev'=Append(ev,n) /\ UNCHANGED <<phase,bad>>
Blocked(n) == \E p \in Par(Edges,n) : phase[p]#"succeeded"
Dispatch == ev#<<>> /\ LET n==Head(ev) IN
  IF Blocked(n) THEN ev'=Tail(ev) /\ UNCHANGED <<phase,bad,watches>>
  ELSE /\ ev'=Tail(ev) /\ phase'=[phase EXCEPT ![n]="running"]
       /\ bad'=(bad \/ \E p \in Par(Declared,n) : phase[p]#"succeeded") /\ UNCHANGED watches
KidSeq(n) == IF n="a" THEN IF <<"a","c">> \in Edges THEN <<"b","c">> ELSE <<"b">> ELSE IF n="b" THEN <<"c">> ELSE <<>>
Finish(n) == phase[n]="running" /\ phase'=[phase EXCEPT ![n]="succeeded"] /\ ev'=ev \o KidSeq(n) /\ UNCHANGED <<watches,bad>>
Fail(n) == phase[n]="running" /\ phase'=[phase EXCEPT ![n]="failed"] /\ UNCHANGED <<ev,watches,bad>>
Next == Dispatch \/ \E n \in N : Watch(n) \/ Finish(n) \/ Fail(n)
Spec == Init /\ [][Next]_v
NoStartBeforeDeclaredDep == ~bad
====
