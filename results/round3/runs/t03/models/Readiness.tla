---- MODULE Readiness ----
(* run.go:485-504 + probe.go:45-57, successThreshold=1, failureThreshold=3 *)
EXTENDS Naturals
CONSTANTS Fix, HasPorts
VARIABLES succ, fail, everReady, unready, gen, seen, starts, pend, begun
v == <<succ,fail,everReady,unready,gen,seen,starts,pend,begun>>
Init == succ=0 /\ fail=0 /\ everReady=FALSE /\ unready=FALSE /\ gen=0 /\ seen=0 /\ starts=0 /\ pend=0 /\ begun=FALSE
Begin == /\ ~begun /\ begun'=TRUE       \* t.Ports==nil => running + queueChildren, probe ignored
         /\ IF ~HasPorts /\ ~Fix THEN gen'=gen+1 /\ pend'=pend+1 ELSE UNCHANGED <<gen,pend>>
         /\ UNCHANGED <<succ,fail,everReady,unready,seen,starts>>
ProbeOK == /\ begun /\ ~unready /\ succ<2 /\ gen<3 /\ succ'=succ+1 /\ fail'=0
           /\ IF succ'=1 /\ (Fix => ~everReady)
              THEN gen'=gen+1 /\ pend'=pend+1 ELSE UNCHANGED <<gen,pend>>
           /\ everReady'=TRUE /\ UNCHANGED <<unready,seen,starts,begun>>
ProbeBad == /\ begun /\ ~unready /\ fail'=fail+1 /\ succ'=0 /\ unready'=(fail'=3)
            /\ UNCHANGED <<everReady,gen,seen,starts,pend,begun>>
Main == /\ pend>0 /\ ~unready /\ pend'=pend-1
        /\ IF starts=0 \/ gen>seen THEN starts'=starts+1 /\ seen'=gen ELSE UNCHANGED <<starts,seen>>
        /\ UNCHANGED <<succ,fail,everReady,unready,gen,begun>>
Next == Begin \/ ProbeOK \/ ProbeBad \/ Main
Spec == Init /\ [][Next]_v
ChildNeedsReady == starts>0 => everReady
BlipDoesNotRestartChildren == ~unready => starts<=1
====
