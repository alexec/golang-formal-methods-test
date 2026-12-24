------------------------------- MODULE EarlyExit -------------------------------
\* Requested P -> C, both jobs, had succeeded; a watched file re-runs P while a third
\* requested job keeps kit alive, then ends (run.go:285-325,426-430,564-580).
EXTENDS Sequences, Naturals
CONSTANT Fix
VARIABLES p, pc, cSeen, out, ev, other, exited
vars == <<p,pc,cSeen,out,ev,other,exited>>
Init == p="running" /\ pc="run" /\ cSeen=1 /\ out=1 /\ ev= <<>> /\ other="running" /\ exited=FALSE
Other == other="running" /\ other'="succeeded" /\ ev'=Append(ev,"poison") /\ UNCHANGED <<p,pc,cSeen,out,exited>>
Succeed ==
           /\ pc="run" /\ p'="succeeded" /\ out'=2 /\ pc'="queue"
           /\ ev'=(IF Fix THEN ev \o <<"C","poison">> ELSE Append(ev,"poison")) /\ UNCHANGED <<cSeen,other,exited>>
Queue == pc="queue" /\ pc'="done" /\ ev'=(IF Fix THEN ev ELSE Append(ev,"C")) /\ UNCHANGED <<p,cSeen,out,other,exited>>
Main ==
        /\ ~exited /\ ev# <<>> /\ ev'=Tail(ev)
        /\ IF Head(ev)="C" THEN cSeen'=out /\ UNCHANGED exited
           ELSE exited'=(p="succeeded" /\ other="succeeded" /\ (Fix => cSeen=out)) /\ UNCHANGED cSeen
        /\ UNCHANGED <<p,pc,out,other>>
Next == Other\/Succeed\/Queue\/Main
Spec == Init /\ [][Next]_vars
NoStaleSuccess == exited => cSeen=out
=============================================================================
