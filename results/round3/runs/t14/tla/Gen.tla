---- MODULE Gen ----
\* run.go:557 (succeeded) -> 561 (hook) -> 573 queueChildren/429 nextGen ; dispatch.go:16 fresh ; run.go:352-372
EXTENDS Naturals, Sequences
CONSTANT Fixed
P == {"a","b"}
VARIABLES phase, gen, pc, ev, last, runs
v == <<phase,gen,pc,ev,last,runs>>
Init == phase=[p \in P|->"running"] /\ gen=[p \in P|->0] /\ pc=[p \in P|->"run"] /\ ev= <<>> /\ last= <<>> /\ runs=0
Succeed(p) == pc[p]="run" /\ phase'=[phase EXCEPT ![p]="succeeded"] /\ pc'=[pc EXCEPT ![p]="hook"]
   /\ gen'=(IF Fixed THEN [gen EXCEPT ![p]=@+1] ELSE gen) /\ UNCHANGED <<ev,last,runs>>
Queue(p) == pc[p]="hook" /\ gen'=(IF Fixed THEN gen ELSE [gen EXCEPT ![p]=@+1]) /\ ev'=Append(ev,"c") /\ pc'=[pc EXCEPT ![p]="done"] /\ UNCHANGED <<phase,last,runs>>
Fresh == last= <<>> \/ \E p \in P : gen[p]>last[1][p]
Main == ev#<<>> /\ ev'=Tail(ev) /\ IF (\E p \in P : phase[p]#"succeeded") \/ ~Fresh THEN UNCHANGED <<phase,gen,pc,last,runs>>
   ELSE last'= <<gen>> /\ runs'=runs+1 /\ UNCHANGED <<phase,gen,pc>>
Next == Main \/ \E p \in P : Succeed(p) \/ Queue(p)
Spec == Init /\ [][Next]_v
ChildRunsOnce == runs <= 1
ChildRuns == (\A p \in P:pc[p]="done") /\ ev= <<>> => runs>=1
====
