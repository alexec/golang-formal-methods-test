---- MODULE ServiceGen ----
\* run.go:347-389,482-515; dispatch.go:16-27; task_node.go:43-51
\* Service S is the parent of service C; both restart ("Always").
EXTENDS Naturals, Sequences
CONSTANTS Fixed, MaxCrash
VARIABLES ph, ev, gen, seen, timer, crashes, inst, cSaw
vars == <<ph,ev,gen,seen,timer,crashes,inst,cSaw>>
T == {"S","C"}
Init == /\ ph=[t \in T |-> "pending"] /\ ev= <<"S">> /\ gen=0 /\ seen=99 (* 99 = no last run *)
        /\ timer=[t \in T |-> FALSE] /\ crashes=0 /\ inst=0 /\ cSaw=0
Ready(t) == /\ ph[t]="starting" /\ ph'=[ph EXCEPT ![t]="running"]
            /\ gen' = IF t="S" /\ Fixed THEN gen+1 ELSE gen
            /\ ev' = IF t="S" THEN Append(ev,"childC") ELSE ev
            /\ UNCHANGED <<seen,timer,crashes,inst,cSaw>>
Crash(t) == /\ ph[t]="running" /\ crashes<MaxCrash /\ crashes'=crashes+1
            /\ ph'=[ph EXCEPT ![t]="failed"] /\ timer'=[timer EXCEPT ![t]=TRUE]
            /\ UNCHANGED <<ev,gen,seen,inst,cSaw>>
Restart(t) == /\ timer[t] /\ timer'=[timer EXCEPT ![t]=FALSE] /\ ev'=Append(ev,t)
              /\ UNCHANGED <<ph,gen,seen,crashes,inst,cSaw>>
Main == /\ ev # <<>> /\ ev'=Tail(ev) /\ UNCHANGED crashes
        /\ LET e==Head(ev) IN
           IF e="S" THEN /\ ph'=[ph EXCEPT !["S"]="starting"] /\ inst'=inst+1
                         /\ timer'=[timer EXCEPT !["S"]=FALSE] /\ UNCHANGED <<gen,seen,cSaw>>
           ELSE IF ph["S"]="running" /\ (e="C" \/ seen=99 \/ gen>seen)
                THEN /\ ph'=[ph EXCEPT !["C"]="starting"] /\ seen'=gen /\ cSaw'=inst
                     /\ timer'=[timer EXCEPT !["C"]=FALSE] /\ UNCHANGED <<gen,inst>>
                ELSE UNCHANGED <<ph,gen,seen,timer,inst,cSaw>>
Next == Main \/ \E t \in T: Ready(t) \/ Crash(t) \/ Restart(t)
Spec == Init /\ [][Next]_vars
Quiet == ev= <<>> /\ \A t \in T: ~timer[t] /\ ph[t] # "starting"
ChildAlive == (Quiet /\ ph["S"]="running") => ph["C"]="running"
ChildRerun == (Quiet /\ ph["S"]="running") => cSaw=inst
====
