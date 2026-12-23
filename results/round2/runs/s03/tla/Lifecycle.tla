------------------------------ MODULE Lifecycle ------------------------------
\* One task: run goroutine (run.go:386-568), probe failure callbacks (467-486),
\* poison-pill handling (277-336) and shutdown result (225-272).
EXTENDS Naturals, Sequences
CONSTANTS Policy, Service, Sem, Env,   \* Env: subset of {"probe","watch","intr","exitfail","exitok"}
          FixProbe, FixSem, FixOnFailure, FixSvcNever
MaxRuns == 3
VARIABLES phase, pc, canc, gctx, ev, n, holder, used, probeFail, procFail, completed, badExit, result
vars == <<phase,pc,canc,gctx,ev,n,holder,used,probeFail,procFail,completed,badExit,result>>
R == 1..MaxRuns
Init == /\ phase="pending" /\ pc=[i \in R |-> "none"] /\ canc=[i \in R |-> FALSE]
        /\ gctx=FALSE /\ ev= <<"T">> /\ n=0 /\ holder=0 /\ used={} /\ probeFail=[i \in R |-> FALSE]
        /\ procFail=FALSE /\ completed=FALSE /\ badExit=FALSE /\ result="none"
Cx(i) == canc[i] \/ gctx
Pill == Append(ev,"pill")
Main == /\ ~gctx /\ ev # <<>>
        /\ IF Head(ev) = "T"
           THEN /\ n < MaxRuns /\ n' = n+1
                /\ canc' = IF n > 0 THEN [canc EXCEPT ![n] = TRUE] ELSE canc
                /\ pc' = [pc EXCEPT ![n+1] = "lock"] /\ ev' = Tail(ev)
                /\ UNCHANGED <<phase,gctx,holder,used,probeFail,procFail,completed,badExit,result>>
           ELSE /\ ev' = Tail(ev)
                /\ LET failExit == phase = "failed" /\ Policy = "Never"
                       comp == \/ phase = "succeeded"
                               \/ phase = "running" /\ Service /\ ~FixSvcNever
                       done == comp /\ Policy # "Always"
                   IN /\ gctx' = (failExit \/ done)
                      /\ completed' = done
                      /\ badExit' = (failExit /\ ~procFail /\ \A i \in R : ~probeFail[i])
                /\ UNCHANGED <<phase,pc,canc,n,holder,used,probeFail,procFail,result>>
Lock(i) == /\ pc[i]="lock" /\ holder=0
           /\ IF Cx(i) THEN /\ pc'=[pc EXCEPT ![i]="done"] /\ ev'=Pill /\ UNCHANGED <<phase,holder>>
              ELSE /\ holder'=i /\ phase'="waiting" /\ ev'=Pill
                   /\ pc'=[pc EXCEPT ![i]= IF Sem THEN "sem" ELSE "start"]
           /\ UNCHANGED <<canc,gctx,n,used,probeFail,procFail,completed,badExit,result>>
SemCancelled(i) == /\ pc[i]="sem" /\ Cx(i) /\ holder'=0 /\ pc'=[pc EXCEPT ![i]="done"]
                   /\ phase' = IF FixSem THEN "cancelled" ELSE "failed"    \* line 457
                   /\ ev'=Pill
                   /\ UNCHANGED <<canc,gctx,n,used,probeFail,procFail,completed,badExit,result>>
Start(i) == /\ pc[i]="start" /\ phase'="running" /\ ev'=Pill /\ pc'=[pc EXCEPT ![i]="proc"]
            /\ UNCHANGED <<canc,gctx,n,holder,used,probeFail,procFail,completed,badExit,result>>
ProbeFails(i) == /\ "probe" \in Env \ used /\ Service /\ pc[i] \in {"proc","restart"} /\ ~Cx(i)
                 /\ used' = used \cup {"probe"} /\ probeFail'=[probeFail EXCEPT ![i]=TRUE]
                 /\ phase'="failed" /\ ev'=Pill /\ canc'=[canc EXCEPT ![i]=TRUE]
                 /\ UNCHANGED <<pc,gctx,n,holder,procFail,completed,badExit,result>>
RunCancelled(i) == /\ pc[i]="proc" /\ Cx(i)
                   /\ IF FixProbe /\ probeFail[i]
                      THEN phase'="failed" /\ pc'=[pc EXCEPT ![i]="restart"] /\ UNCHANGED holder
                      ELSE phase'="cancelled" /\ pc'=[pc EXCEPT ![i]="done"] /\ holder'=0  \* 546-549
                   /\ ev'=Pill
                   /\ UNCHANGED <<canc,gctx,n,used,probeFail,procFail,completed,badExit,result>>
Exit(i,k) == /\ pc[i]="proc" /\ ~Cx(i) /\ k \in Env \ used /\ used'=used \cup {k}
             /\ procFail' = (procFail \/ k="exitfail")
             /\ phase' = IF k="exitfail" THEN "failed" ELSE "succeeded"
             /\ ev'=Pill /\ pc'=[pc EXCEPT ![i]="restart"]
             /\ UNCHANGED <<canc,gctx,n,holder,probeFail,completed,badExit,result>>
WantRestart == Policy="Always" \/ (FixOnFailure /\ Policy="OnFailure" /\ phase="failed")
Restart(i) == /\ pc[i]="restart" /\ holder'=0 /\ pc'=[pc EXCEPT ![i]="done"]
              /\ IF WantRestart /\ ~(IF FixProbe /\ probeFail[i] THEN gctx ELSE Cx(i))
                 THEN canc'=[canc EXCEPT ![i]=TRUE] /\ ev'=Append(ev,"T")
                 ELSE UNCHANGED <<canc,ev>>
              /\ UNCHANGED <<phase,gctx,n,used,probeFail,procFail,completed,badExit,result>>
Watch == /\ "watch" \in Env \ used /\ ~gctx /\ n>0 /\ used'=used \cup {"watch"} /\ ev'=Append(ev,"T")
         /\ UNCHANGED <<phase,pc,canc,gctx,n,holder,probeFail,procFail,completed,badExit,result>>
Intr == /\ "intr" \in Env \ used /\ ~gctx /\ used'=used \cup {"intr"} /\ gctx'=TRUE
        /\ UNCHANGED <<phase,pc,canc,ev,n,holder,probeFail,procFail,completed,badExit,result>>
Finish == /\ gctx /\ result="none" /\ \A i \in R : pc[i] \in {"none","done"}
          /\ result' = IF phase="failed" THEN "error" ELSE "ok"
          /\ UNCHANGED <<phase,pc,canc,gctx,ev,n,holder,used,probeFail,procFail,completed,badExit>>
Sys == Main \/ Finish \/ \E i \in R : Lock(i) \/ SemCancelled(i) \/ Start(i) \/ RunCancelled(i) \/ Restart(i)
Next == Sys \/ Watch \/ Intr \/ \E i \in R : ProbeFails(i) \/ \E k \in {"exitfail","exitok"} : Exit(i,k)
Spec == Init /\ [][Next]_vars /\ WF_vars(Sys)
AnyProbeFail == \E i \in R : probeFail[i]
\* A failed task is started again (policy Always/OnFailure), unless kit stops.
RestartsAfterFailure == (procFail \/ AnyProbeFail) ~> (n >= 2 \/ gctx)
\* With restartPolicy Never, a probe failure ends kit with an error.
ProbeFailExits == AnyProbeFail ~> (result # "none")
ProbeFailReported == (result # "none" /\ AnyProbeFail /\ "intr" \notin used) => result = "error"
NoFalseFailure == result = "error" => (procFail \/ AnyProbeFail)
NoSpuriousExit == ~badExit
ServiceNotKilledWhenReady == completed => phase # "running"
=============================================================================
