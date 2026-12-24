------------------------------ MODULE Sched ------------------------------
\* internal/run.go main loop + task goroutine, dispatch.go, task_node.go,
\* verified/phase/phase.go. Fixes selects repaired variants; {} = code as is.
\* Abstractions: unbounded events channel, no poison pill, no shutdown,
\* no hook body (only the window it opens between "succeeded" and nextGen).
EXTENDS Naturals, Sequences, FiniteSets
CONSTANTS Scenario, Fixes, MaxFail
Tasks == CASE Scenario \in {"jobs"} -> {"A","B","C"}
           [] Scenario = "stall" -> {"J","S","C"}
           [] Scenario = "noports" -> {"S","C"}
           [] Scenario = "onfailure" -> {"J"}
           [] Scenario \in {"probe","logfile"} -> {"S"}
Parents(t) == CASE t="C" /\ Scenario="jobs" -> <<"A","B">>
                [] t="C" /\ Scenario="stall" -> <<"S","J">>
                [] t="C" /\ Scenario="noports" -> <<"S">>
                [] OTHER -> <<>>
PSet(t) == {Parents(t)[i] : i \in 1..Len(Parents(t))}
Children(t) == {x \in Tasks : t \in PSet(x)}
Service(t) == t="S"
Ports(t) == Scenario # "noports"           \* only read for services
Policy(t) == IF t="S" THEN "Always" ELSE IF Scenario="onfailure" THEN "OnFailure" ELSE "Never"
CanStall == Scenario = "stall"
CanLogFail == Scenario = "logfile"
CanProbeFail == Scenario = "probe"
CanExitFail == Scenario \in {"onfailure","jobs"}
Fix(f) == f \in Fixes

VARIABLES phase, up, stalledFrom, gen, events, last, pc, cancelled, next,
          starts, fails, badStart, needRestart
vars == <<phase, up, stalledFrom, gen, events, last, pc, cancelled, next,
          starts, fails, badStart, needRestart>>
\* up[t] (ghost): job finished ok / service passed its readiness probe, this run
Roots == {t \in Tasks : Parents(t) = <<>>}
Perms(S) == {q \in [1..Cardinality(S) -> S] : \A i,j \in DOMAIN q : i#j => q[i]#q[j]}
Init == /\ phase=[t \in Tasks |-> "pending"] /\ up=[t \in Tasks |-> FALSE]
        /\ stalledFrom=[t \in Tasks |-> ""] /\ gen=[t \in Tasks |-> 0]
        /\ \E q \in Perms(Roots) : events=[i \in 1..Cardinality(Roots) |-> <<"name",q[i]>>]
        /\ last=[t \in Tasks |-> <<>>]     \* <<>> = never ran
        /\ pc=[t \in Tasks |-> "idle"] /\ cancelled=[t \in Tasks |-> ""]
        /\ next=[t \in Tasks |-> FALSE] /\ starts=[t \in Tasks |-> 0]
        /\ fails=0 /\ badStart=FALSE /\ needRestart=[t \in Tasks |-> FALSE]
PhaseBlocks(p) ==                                    \* phase.Blocked
  CASE phase[p]="running" -> ~Service(p)
    [] phase[p]="stalled" -> ~Service(p) \/ (Fix("stalled") /\ stalledFrom[p]="starting")
    [] phase[p] \in {"succeeded","skipped"} -> FALSE
    [] OTHER -> TRUE
Blocked(t) == LET ps == Parents(t) IN
  IF ps = <<>> THEN FALSE
  ELSE IF Fix("blocked") THEN \E p \in PSet(t) : PhaseBlocks(p)
  ELSE PhaseBlocks(ps[Len(ps)])                      \* run.go:351 last one wins
Gens(t) == [p \in PSet(t) |-> gen[p]]
Fresh(t) == last[t] = <<>> \/ \E p \in PSet(t) : gen[p] > last[t][1][p]
Main == /\ events # <<>>
        /\ LET k == Head(events)[1]  t == Head(events)[2] IN
           /\ events' = Tail(events)
           /\ IF Blocked(t) \/ (k="child" /\ ~Fresh(t))
              THEN UNCHANGED <<last,cancelled,next,starts,badStart,needRestart>>
              ELSE /\ last' = [last EXCEPT ![t] = <<Gens(t)>>]
                   /\ cancelled' = [cancelled EXCEPT ![t] = IF pc[t]="idle" THEN "" ELSE "new"]
                   /\ next' = [next EXCEPT ![t] = TRUE]
                   /\ starts' = [starts EXCEPT ![t] = @+1]
                   /\ badStart' = (badStart \/ \E p \in PSet(t) : ~up[p])
                   /\ needRestart' = [needRestart EXCEPT ![t] = FALSE]
        /\ UNCHANGED <<phase,up,stalledFrom,gen,pc,fails>>
KidEvents(t) == LET S == Children(t) IN
  IF S = {} THEN <<>> ELSE <<<<"child", CHOOSE x \in S : TRUE>>>>   \* at most one child here
Begin(t) == /\ pc[t]="idle" /\ next[t]
            /\ next'=[next EXCEPT ![t]=FALSE] /\ cancelled'=[cancelled EXCEPT ![t]=""]
            /\ phase'=[phase EXCEPT ![t]="waiting"] /\ up'=[up EXCEPT ![t]=FALSE]
            /\ pc'=[pc EXCEPT ![t]="launch"]
            /\ UNCHANGED <<stalledFrom,gen,events,last,starts,fails,badStart,needRestart>>
Launch(t) ==
   /\ pc[t]="launch" /\ pc'=[pc EXCEPT ![t]="run"]
   /\ LET early == Service(t) /\ ~Ports(t) /\ ~Fix("readiness")      \* run.go:489
      IN /\ phase'=[phase EXCEPT ![t]=IF Service(t) /\ ~early THEN "starting" ELSE "running"]
         /\ gen'=[gen EXCEPT ![t]=IF early THEN @+1 ELSE @]
         /\ events'=IF early THEN events \o KidEvents(t) ELSE events
   /\ UNCHANGED <<up,stalledFrom,last,cancelled,next,starts,fails,badStart,needRestart>>
ProbeOK(t) ==
   /\ pc[t]="run" /\ Service(t) /\ ~up[t] /\ cancelled[t]=""
   /\ phase'=[phase EXCEPT ![t]="running"] /\ up'=[up EXCEPT ![t]=TRUE]
   /\ gen'=[gen EXCEPT ![t]=@+1] /\ events'=events \o KidEvents(t)
   /\ UNCHANGED <<stalledFrom,last,pc,cancelled,next,starts,fails,badStart,needRestart>>
ProbeFail(t) ==
   /\ CanProbeFail /\ pc[t]="run" /\ Service(t) /\ cancelled[t]="" /\ fails<MaxFail
   /\ fails'=fails+1 /\ phase'=[phase EXCEPT ![t]="failed"] /\ up'=[up EXCEPT ![t]=FALSE]
   /\ cancelled'=[cancelled EXCEPT ![t]="probe"] /\ needRestart'=[needRestart EXCEPT ![t]=TRUE]
   /\ UNCHANGED <<stalledFrom,gen,events,last,pc,next,starts,badStart>>
Stall(t) ==
   /\ CanStall /\ pc[t]="run" /\ phase[t] \in {"starting","running"}
   /\ stalledFrom'=[stalledFrom EXCEPT ![t]=phase[t]] /\ phase'=[phase EXCEPT ![t]="stalled"]
   /\ UNCHANGED <<up,gen,events,last,pc,cancelled,next,starts,fails,badStart,needRestart>>
ExitCancelled(t) ==
   /\ pc[t]="run" /\ cancelled[t]#""
   /\ IF cancelled[t]="probe" /\ Fix("proberestart")
      THEN pc'=[pc EXCEPT ![t]="postfail"] /\ UNCHANGED phase
      ELSE pc'=[pc EXCEPT ![t]="idle"] /\ phase'=[phase EXCEPT ![t]="cancelled"]
   /\ up'=[up EXCEPT ![t]=FALSE]
   /\ UNCHANGED <<stalledFrom,gen,events,last,cancelled,next,starts,fails,badStart,needRestart>>
ExitFail(t) ==
   /\ CanExitFail /\ pc[t]="run" /\ cancelled[t]="" /\ fails<MaxFail
   /\ fails'=fails+1 /\ phase'=[phase EXCEPT ![t]="failed"] /\ pc'=[pc EXCEPT ![t]="postfail"]
   /\ needRestart'=[needRestart EXCEPT ![t]=TRUE] /\ up'=[up EXCEPT ![t]=FALSE]
   /\ UNCHANGED <<stalledFrom,gen,events,last,cancelled,next,starts,badStart>>
LogFail(t) ==
   /\ CanLogFail /\ pc[t]="run" /\ cancelled[t]="" /\ ~up[t] /\ fails<MaxFail  \* run.go:510
   /\ fails'=fails+1 /\ phase'=[phase EXCEPT ![t]="failed"]
   /\ needRestart'=[needRestart EXCEPT ![t]=TRUE]
   /\ pc'=[pc EXCEPT ![t]=IF Fix("logfile") THEN "postfail" ELSE "idle"]
   /\ UNCHANGED <<up,stalledFrom,gen,events,last,cancelled,next,starts,badStart>>
PostFail(t) ==
   /\ pc[t]="postfail" /\ pc'=[pc EXCEPT ![t]="idle"]
   /\ events'=IF Policy(t)="Always" \/ (Fix("onfailure") /\ Policy(t)="OnFailure")
              THEN Append(events,<<"name",t>>) ELSE events          \* run.go:560
   /\ UNCHANGED <<phase,up,stalledFrom,gen,last,cancelled,next,starts,fails,badStart,needRestart>>
ExitOK(t) ==
   /\ pc[t]="run" /\ ~Service(t) /\ cancelled[t]=""
   /\ phase'=[phase EXCEPT ![t]="succeeded"] /\ up'=[up EXCEPT ![t]=TRUE]
   /\ gen'=[gen EXCEPT ![t]=IF Fix("gen") THEN @+1 ELSE @]
   /\ pc'=[pc EXCEPT ![t]="postok"]
   /\ UNCHANGED <<stalledFrom,events,last,cancelled,next,starts,fails,badStart,needRestart>>
PostOK(t) ==
   /\ pc[t]="postok" /\ pc'=[pc EXCEPT ![t]="idle"]      \* after hook: queueChildren
   /\ gen'=[gen EXCEPT ![t]=IF Fix("gen") THEN @ ELSE @+1]
   /\ events'=events \o KidEvents(t)
   /\ UNCHANGED <<phase,up,stalledFrom,last,cancelled,next,starts,fails,badStart,needRestart>>
Next == Main \/ \E t \in Tasks : Begin(t) \/ Launch(t) \/ ProbeOK(t) \/ ProbeFail(t) \/ Stall(t)
          \/ ExitCancelled(t) \/ ExitFail(t) \/ LogFail(t) \/ PostFail(t) \/ ExitOK(t) \/ PostOK(t)
Spec == Init /\ [][Next]_vars
DepsReady == ~badStart
\* t is at rest: nothing queued or running can start it again
AtRest(t) == events = <<>> /\ pc[t]="idle" /\ ~next[t]
Restarted == \A t \in Tasks : (needRestart[t] /\ Policy(t) \in {"Always","OnFailure"}) => ~AtRest(t)
RunOnce == \A t \in Tasks : starts[t] <= 1
\* sanity probe, expected to be violated: C is reachable
CNeverStarts == "C" \in Tasks => starts["C"] = 0
==========================================================================
