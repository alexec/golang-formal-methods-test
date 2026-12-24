------------------------------ MODULE Dispatch ------------------------------
\* run.go:354-392,435-444,564-580 + dispatch.go. Jobs P1,P2 are parents of C.
EXTENDS Naturals, Sequences
CONSTANT Fix
P == {1,2}
VARIABLES phase, gen, ppc, ev, last, starts
vars == <<phase,gen,ppc,ev,last,starts>>
Init ==
        /\ phase=[p \in P|->"running"] /\ gen=[p \in P|->0]
        /\ ppc=[p \in P|->"run"] /\ ev= <<>> /\ last= <<>> /\ starts=0
SetSucceeded(p) ==
        /\ ppc[p]="run" /\ phase'=[phase EXCEPT ![p]="succeeded"]
        /\ gen'=IF Fix THEN [gen EXCEPT ![p]=@+1] ELSE gen
        /\ ppc'=[ppc EXCEPT ![p]="hook"] /\ UNCHANGED <<ev,last,starts>>
NextGen(p) ==
        /\ ppc[p]="hook" /\ gen'=IF Fix THEN gen ELSE [gen EXCEPT ![p]=@+1]
        /\ ppc'=[ppc EXCEPT ![p]="queue"] /\ UNCHANGED <<phase,ev,last,starts>>
Queue(p) ==
        /\ ppc[p]="queue" /\ ev'=Append(ev,"C") /\ ppc'=[ppc EXCEPT ![p]="done"]
        /\ UNCHANGED <<phase,gen,last,starts>>
Main ==
        /\ ev # <<>> /\ ev'=Tail(ev)
        /\ IF (\E p \in P: phase[p]#"succeeded")
              \/ (last # <<>> /\ ~\E p \in P: gen[p]>last[p])
           THEN UNCHANGED <<last,starts>>
           ELSE last'=gen /\ starts'=starts+1
        /\ UNCHANGED <<phase,gen,ppc>>
Next == Main \/ \E p \in P: SetSucceeded(p)\/NextGen(p)\/Queue(p)
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
OneRun == starts <= 1
Runs == <>(starts >= 1)
=============================================================================
