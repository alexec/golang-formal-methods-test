------------------------------- MODULE Sched -------------------------------
(* Model of internal/run.go main loop + task goroutines + probeLoop.        *)
(* Each action names the run.go lines it abstracts. Poison pills that would *)
(* be adjacent in the FIFO are coalesced. Channel capacity is not modelled. *)
EXTENDS Naturals, Sequences, FiniteSets, TLC
CONSTANTS Tasks, Edges, Requested, Service, NoPorts, ReadyProbe, LiveProbe,
          PolicyT,      \* [Tasks -> {"Always","Never","OnFailure"}]
          Sema,         \* tasks sharing one semaphore with a single seat
          RetNil,       \* tasks whose proc.Run returns nil on cancel (k8s)
          CanFail, CanOK, CanStall, Blips,
          WatchT, MaxWatch, Sigint, MaxRuns,
          Fix           \* names of repairs switched on (controls)
VARIABLES phase, saved, gen, last, evq, pc, canc, probe, live, sem, g, watches,
          everReady, okEnd, hist, dropped, main, completed
vars == <<phase,saved,gen,last,evq,pc,canc,probe,live,sem,g,watches,everReady,okEnd,hist,dropped,main,completed>>
R == 1..MaxRuns
Par(t) == {e[1] : e \in {x \in Edges : x[2]=t}}
Chi(t) == {e[2] : e \in {x \in Edges : x[1]=t}}
RECURSIVE S2Q(_)
S2Q(S) == IF S={} THEN <<>> ELSE LET x==CHOOSE x \in S:TRUE IN <<x>> \o S2Q(S\{x})
Poison == <<"poison","">>
AddP(q) == IF Len(q)>0 /\ q[Len(q)]=Poison THEN q ELSE Append(q,Poison)
Kids(t) == S2Q({<<"child",c>> : c \in Chi(t)})
NRuns(t) == Cardinality({n \in R : pc[t][n] # "none"})
Blocked(t) == CASE phase[t] \in {"running","stalled"} ->
                     (t \notin Service) \/ ("stall" \in Fix /\ phase[t]="stalled" /\ saved[t]="starting")
                [] phase[t] \in {"succeeded","skipped"} -> FALSE
                [] OTHER -> TRUE
Dead(t,n) == canc[t][n] \/ g
Log(x) == hist' = hist \cup {x}
Init ==
  /\ phase=[t \in Tasks|->"pending"] /\ saved=[t \in Tasks|->""]
  /\ gen=[t \in Tasks|->0] /\ last=[t \in Tasks|->[p \in Tasks|->0]]
  /\ evq = S2Q({<<"task",t>> : t \in {x \in Tasks : Par(x)={}}})
  /\ pc=[t \in Tasks|->[n \in R|->"none"]] /\ canc=[t \in Tasks|->[n \in R|->FALSE]]
  /\ probe=[t \in Tasks|->[n \in R|->"off"]] /\ live=[t \in Tasks|->[n \in R|->"off"]]
  /\ sem="" /\ g=FALSE /\ watches=0 /\ everReady={} /\ okEnd=[t \in Tasks|->0]
  /\ hist={} /\ dropped={} /\ main="loop" /\ completed=FALSE

(* ---- main loop, run.go:223-373 ---- *)
MainPoison ==
  /\ main="loop" /\ evq#<<>> /\ Head(evq)=Poison /\ evq'=Tail(evq)
  /\ LET failNever == \E t \in Tasks : phase[t]="failed" /\ PolicyT[t]="Never"
         comp(t) == \/ phase[t] \in {"succeeded","skipped"}
                    \/ phase[t] \in {"running","stalled"} /\ t \in Service
         pend == {t \in Requested : ~(comp(t) /\ PolicyT[t]#"Always"
                       /\ ~("svcexit" \in Fix /\ t \in Service /\ phase[t]#"succeeded"))}
     IN /\ completed' = (completed \/ pend={})
        /\ g' = (g \/ failNever \/ pend={})
        /\ hist' = hist \cup (IF pend={} /\ ~g THEN {<<"complete","">>} \cup {<<"completeWhile",t>> : t \in {x \in Requested : phase[x] \in {"running","stalled"}}} ELSE {})
                       \cup (IF failNever /\ ~g THEN {<<"abort","">>} ELSE {})
  /\ UNCHANGED <<phase,saved,gen,last,pc,canc,probe,live,sem,watches,everReady,okEnd,dropped,main>>
MainTask ==
  /\ main="loop" /\ evq#<<>> /\ Head(evq)#Poison
  /\ LET k==Head(evq)[1]  t==Head(evq)[2]  n==NRuns(t)+1
         bl == \E p \in Par(t) : Blocked(p)
         fresh == NRuns(t)=0 \/ \E p \in Par(t) : gen[p]>last[t][p]
     IN IF bl \/ (k="child" /\ ~fresh)
        THEN /\ evq'=Tail(evq) /\ dropped' = IF bl /\ k="child" THEN dropped \cup {t} ELSE dropped
             /\ UNCHANGED <<last,pc,canc,hist>>
        ELSE /\ n<=MaxRuns /\ evq'=Tail(evq)
             /\ last'=[last EXCEPT ![t]=[p \in Tasks|->IF p \in Par(t) THEN gen[p] ELSE 0]]
             /\ canc'=[canc EXCEPT ![t]=[m \in R|->IF m<n THEN TRUE ELSE @[m]]]
             /\ pc'=[pc EXCEPT ![t][n]="lock"]
             /\ Log(<<"started",t,{p \in Par(t) : p \in Service /\ p \notin everReady}>>)
             /\ UNCHANGED dropped
  /\ UNCHANGED <<phase,saved,gen,probe,live,sem,g,watches,everReady,okEnd,main,completed>>
AllDone == \A t \in Tasks, n \in R : pc[t][n] \in {"none","done"}
MainExit ==
  /\ main="loop" /\ g /\ AllDone
  /\ main' = IF \E t \in Tasks : phase[t]="failed" THEN "exit1" ELSE "exit0"
  /\ UNCHANGED <<phase,saved,gen,last,evq,pc,canc,probe,live,sem,g,watches,everReady,okEnd,hist,dropped,completed>>

(* ---- task goroutine, run.go:386-574 ---- *)
Set(t,ph) == phase'=[phase EXCEPT ![t]=ph]
Go(t,n,x) == pc'=[pc EXCEPT ![t][n]=x]
Finish(t,n) ==
  /\ Go(t,n,"done") /\ evq'=AddP(evq)
Off(f,t,n) == IF "probeend" \in Fix THEN [f EXCEPT ![t][n]="off"] ELSE f
Lock(t,n) ==
  /\ pc[t][n]="lock" /\ \A m \in R\{n} : pc[t][m] \in {"none","lock","done"}
  /\ IF Dead(t,n) THEN Finish(t,n) /\ UNCHANGED phase
     ELSE Set(t,"waiting") /\ evq'=AddP(evq) /\ Go(t,n,IF t \in Sema THEN "sema" ELSE "launch")
  /\ UNCHANGED <<saved,gen,last,canc,probe,live,sem,g,watches,everReady,okEnd,hist,dropped,main,completed>>
SemaGet(t,n) ==
  /\ pc[t][n]="sema" /\ sem="" /\ sem'=t /\ Go(t,n,"launch")
  /\ UNCHANGED <<phase,saved,gen,last,evq,canc,probe,live,g,watches,everReady,okEnd,hist,dropped,main,completed>>
SemaCancel(t,n) ==
  /\ pc[t][n]="sema" /\ Dead(t,n)
  /\ Set(t, IF "sema" \in Fix THEN "cancelled" ELSE "failed") /\ Finish(t,n)
  /\ Log(<<"semaCancelled",t>>)
  /\ UNCHANGED <<saved,gen,last,canc,probe,live,sem,g,watches,everReady,okEnd,dropped,main,completed>>
Launch(t,n) ==
  /\ pc[t][n]="launch" /\ Go(t,n,"run")          \* 464-496
  /\ probe'=IF t \in ReadyProbe THEN [probe EXCEPT ![t][n]="init"] ELSE probe
  /\ live'=IF t \in LiveProbe THEN [live EXCEPT ![t][n]="ok"] ELSE live
  /\ LET starting == t \in Service /\ (t \notin NoPorts \/ ("noports" \in Fix /\ t \in ReadyProbe))
         direct == t \in Service /\ ~starting IN
     /\ Set(t, IF starting THEN "starting" ELSE "running")
     /\ gen' = IF direct THEN [gen EXCEPT ![t]=@+1] ELSE gen
     /\ evq' = IF direct THEN AddP(evq) \o Kids(t) ELSE AddP(evq)
     /\ everReady' = IF direct /\ t \notin ReadyProbe THEN everReady \cup {t} ELSE everReady
  /\ UNCHANGED <<saved,last,canc,sem,g,watches,okEnd,hist,dropped,main,completed>>
End(t,n,ok) == \* phase write 553-557
  /\ LET fx == ok /\ "gen" \in Fix IN
     /\ Set(t,IF ok THEN "succeeded" ELSE "failed") /\ evq'=AddP(evq)
     /\ gen'=IF fx THEN [gen EXCEPT ![t]=@+1] ELSE gen
  /\ okEnd'=IF ok THEN [okEnd EXCEPT ![t]=IF @<3 THEN @+1 ELSE @] ELSE okEnd
  /\ probe'=Off(probe,t,n) /\ live'=Off(live,t,n)
  /\ Go(t,n,IF ok THEN "hookok" ELSE "hookfail")
ProcExit(t,n) ==
  /\ pc[t][n]="run" /\ ~Dead(t,n)
  /\ \/ t \in CanOK /\ End(t,n,TRUE)
     \/ t \in CanFail /\ End(t,n,FALSE)
  /\ Log(<<"exited",t>>)
  /\ UNCHANGED <<saved,last,canc,sem,g,watches,everReady,dropped,main,completed>>
ProcCancelled(t,n) ==
  /\ pc[t][n]="run" /\ Dead(t,n)          \* 548-551
  /\ IF t \in RetNil /\ "nil" \notin Fix
     THEN End(t,n,TRUE) /\ Log(<<"okHookOnCancel",t>>) /\ UNCHANGED sem
     ELSE /\ IF "live" \in Fix /\ <<"probeFailed",t,n>> \in hist
             THEN Set(t,"failed") /\ Go(t,n,"hookfail") /\ evq'=AddP(evq) /\ UNCHANGED sem
             ELSE Set(t,"cancelled") /\ Finish(t,n) /\ sem'=IF sem=t THEN "" ELSE sem
          /\ UNCHANGED <<gen,okEnd,probe,live,hist>>
  /\ UNCHANGED <<saved,last,canc,g,watches,everReady,dropped,main,completed>>
Hook(t,n) ==
  /\ pc[t][n] \in {"hookok","hookfail"}            \* 560-572
  /\ LET ok == pc[t][n]="hookok" IN
     IF ok THEN (IF PolicyT[t]="Always" /\ "order" \notin Fix THEN Go(t,n,"rstok") ELSE Go(t,n,"queue")) /\ UNCHANGED <<evq,sem>>
     ELSE IF PolicyT[t]#"Never" THEN Go(t,n,"rstfail") /\ UNCHANGED <<evq,sem>>
     ELSE Finish(t,n) /\ sem'=IF sem=t THEN "" ELSE sem
  /\ UNCHANGED <<phase,saved,gen,last,canc,probe,live,g,watches,everReady,okEnd,hist,dropped,main,completed>>
Restart(t,n) ==
  /\ pc[t][n] \in {"rstok","rstfail","rstlast"}            \* 498-506
  /\ LET nxt == IF pc[t][n]="rstok" THEN "queue" ELSE "fin" IN
     \/ /\ Dead(t,n) /\ ~("live" \in Fix /\ ~g /\ <<"probeFailed",t,n>> \in hist)
        /\ Go(t,n,nxt) /\ UNCHANGED <<evq,canc>>
        /\ hist' = hist \cup (IF <<"probeFailed",t,n>> \in hist THEN {<<"restartLost",t>>} ELSE {})
     \/ /\ ~g /\ (~canc[t][n] \/ ("live" \in Fix /\ <<"probeFailed",t,n>> \in hist))
        /\ Go(t,n,nxt) /\ evq'=Append(evq,<<"task",t>>)
        /\ canc'=[canc EXCEPT ![t][n]=TRUE] /\ UNCHANGED hist
  /\ UNCHANGED <<phase,saved,gen,last,probe,live,sem,g,watches,everReady,okEnd,dropped,main,completed>>
Queue(t,n) ==
  /\ pc[t][n]="queue"                             \* 423-432
  /\ gen'=IF "gen" \in Fix THEN gen ELSE [gen EXCEPT ![t]=@+1]
  /\ evq'=evq \o Kids(t)
  /\ Go(t,n,IF "order" \in Fix /\ PolicyT[t]="Always" THEN "rstlast" ELSE "fin")
  /\ UNCHANGED <<phase,saved,last,canc,probe,live,sem,g,watches,everReady,okEnd,hist,dropped,main,completed>>
Fin(t,n) ==
  /\ pc[t][n]="fin" /\ Finish(t,n) /\ sem'=IF sem=t THEN "" ELSE sem
  /\ UNCHANGED <<phase,saved,gen,last,canc,probe,live,g,watches,everReady,okEnd,hist,dropped,main,completed>>

(* ---- probeLoop goroutines (probe.go:20-66) and callbacks 464-484 ---- *)
(* init -> (dial ok) hit -> ready -> blip (one failure, below threshold) -> hit *)
PDial(t,n) ==
  /\ probe[t][n] \in {"init","blip"} /\ ~Dead(t,n) /\ pc[t][n]="run"
  /\ probe'=[probe EXCEPT ![t][n]=IF @="blip" THEN (IF "blip" \in Fix THEN "ready2" ELSE "hit2") ELSE "hit"]
  /\ UNCHANGED <<phase,saved,gen,last,evq,pc,canc,live,sem,g,watches,everReady,okEnd,hist,dropped,main,completed>>
PReady(t,n) ==
  /\ probe[t][n] \in {"hit","hit2"} /\ (("probeend" \in Fix) => ~Dead(t,n))
  /\ Set(t,"running") /\ gen'=[gen EXCEPT ![t]=@+1] /\ evq'=AddP(evq) \o Kids(t)
  /\ probe'=[probe EXCEPT ![t][n]=IF @="hit" THEN "ready" ELSE "ready2"]
  /\ everReady'=everReady \cup {t}
  /\ hist' = hist \cup (IF pc[t][n]#"run" \/ canc[t][n] THEN {<<"staleReady",t,phase[t]>>} ELSE {})
  /\ UNCHANGED <<saved,last,pc,canc,live,sem,g,watches,okEnd,dropped,main,completed>>
PBlip(t,n) ==
  /\ t \in Blips /\ probe[t][n]="ready" /\ ~Dead(t,n) /\ pc[t][n]="run"
  /\ probe'=[probe EXCEPT ![t][n]="blip"] /\ Log(<<"blip",t>>)
  /\ UNCHANGED <<phase,saved,gen,last,evq,pc,canc,live,sem,g,watches,everReady,okEnd,dropped,main,completed>>
(* failure threshold: possible when the process is gone, or (liveness) sick *)
PFail(t,n) ==
  /\ ~Dead(t,n)
  /\ \/ probe[t][n] \in {"init","ready","ready2","blip"} /\ pc[t][n] \in {"rstok","rstfail","hookok","hookfail","done"}
     \/ live[t][n]="ok" /\ pc[t][n] \in {"run","rstok","rstfail","hookok","hookfail","done"}
  /\ hist' = hist \cup {<<"probeFailed",t,n>>} \cup (IF pc[t][n]#"run" THEN {<<"staleFail",t,phase[t]>>} ELSE {})
  /\ Set(t,"failed") /\ evq'=AddP(evq) /\ canc'=[canc EXCEPT ![t][n]=TRUE]
  /\ probe'=[probe EXCEPT ![t][n]="off"] /\ live'=[live EXCEPT ![t][n]="off"]
  /\ UNCHANGED <<saved,gen,last,pc,sem,g,watches,everReady,okEnd,dropped,main,completed>>

(* ---- timers and environment ---- *)
Stall(t) ==
  /\ t \in CanStall /\ phase[t] \in {"starting","running"} /\ <<"stalled",t>> \notin hist
  /\ saved'=[saved EXCEPT ![t]=phase[t]] /\ Set(t,"stalled") /\ Log(<<"stalled",t>>)
  /\ UNCHANGED <<gen,last,evq,pc,canc,probe,live,sem,g,watches,everReady,okEnd,dropped,main,completed>>
Watch(t) ==
  /\ t \in WatchT /\ watches<MaxWatch /\ ~g /\ NRuns(t)>0 /\ watches'=watches+1
  /\ evq'=Append(evq,<<"task",t>>)
  /\ UNCHANGED <<phase,saved,gen,last,pc,canc,probe,live,sem,g,everReady,okEnd,hist,dropped,main,completed>>
Int ==
  /\ Sigint /\ ~g /\ g'=TRUE /\ Log(<<"sigint","">>)
  /\ UNCHANGED <<phase,saved,gen,last,evq,pc,canc,probe,live,sem,watches,everReady,okEnd,dropped,main,completed>>
RunStep(t,n) == Lock(t,n) \/ SemaGet(t,n) \/ SemaCancel(t,n) \/ Launch(t,n) \/ ProcExit(t,n) \/ ProcCancelled(t,n)
     \/ Hook(t,n) \/ Restart(t,n) \/ Queue(t,n) \/ Fin(t,n) \/ PDial(t,n) \/ PReady(t,n) \/ PBlip(t,n) \/ PFail(t,n)
Next == MainPoison \/ MainTask \/ MainExit \/ Int
     \/ \E t \in Tasks : Stall(t) \/ Watch(t) \/ \E n \in R : RunStep(t,n)
Spec == Init /\ [][Next]_vars

(* ---- properties ---- *)
\* a dependent starts only after each service parent was ready once
StartAfterReady == \A x \in hist : x[1]="started" => x[3]={}
\* no watch, restart or failure: a dependent job is dispatched once
OnceOnly(t) == pc[t][2]="none"
ChildOnce == \A t \in Tasks : Par(t)#{} => OnceOnly(t)
\* cancelling a run never turns into a failure of the workflow
CancelNotFailure == ~(\E x \in hist : x[1]="semaCancelled" /\ phase[x[2]]="failed" /\ (main="exit1" \/ (g /\ <<"sigint","">> \notin hist)))
\* a failed probe is reported in the exit status (policy Never)
ProbeFailureReported == ~(main="exit0" /\ \E x \in hist : x[1]="probeFailed")
Quiet == evq = <<>> /\ AllDone /\ ~g
\* a service with policy Always is never left stopped
ServiceRestarted == ~(Quiet /\ \E t \in Service : PolicyT[t]="Always" /\ NRuns(t)>0)
RestartNotLost == ~\E x \in hist : x[1]="restartLost"
\* no phase write by a probe of a run that has ended or been superseded
NoStaleFail == ~\E x \in hist : x[1]="staleFail"
NoStaleReady == ~\E x \in hist : x[1]="staleReady"
NoSuccessOnCancel == ~\E x \in hist : x[1]="okHookOnCancel"
NoCompleteWhileRunning == ~\E x \in hist : x[1]="completeWhile"
\* after a parent has finished ok twice its child has started
NotStarved == \A e \in Edges : okEnd[e[1]]>=2 => NRuns(e[2])>0
\* a task that succeeded cannot make kit exit with a failure
SuccessStays == ~(main="exit1" /\ \E x \in hist : x[1]="staleFail" /\ x[3]="succeeded")
\* a stalled service that never became ready does not complete the workflow
CompleteOnlyReady == <<"complete","">> \in hist => (Requested \cap ReadyProbe) \subseteq everReady
=============================================================================
