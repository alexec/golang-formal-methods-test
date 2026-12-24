------------------------------- MODULE Sched -------------------------------
(* Model of RunSubgraph (internal/run.go) + task_node.go, dispatch.go,
   verified/phase, probe.go callbacks.  Line refs are to run.go unless noted.
   FIFO `events` queue is modelled exactly except for its capacity.
   setStatus + its poison pill are one step (only removes behaviours). *)
EXTENDS Naturals, Sequences, FiniteSets, TLC
CONSTANTS Tasks, Parents, Children, Type, Policy, HasPorts, HasReady, HasLive,
          HasSema, Outcomes, LogFail, Requested, MaxRuns,
          Watch, Stalls, Interrupts, Fix
VARIABLES phase, sfrom, gen, lock, n, runs, seat, q, last, mode, ctxDone,
          completed, result, ready, realFail, badStart, unready, watch, stalls, ints
vars == <<phase, sfrom, gen, lock, n, runs, seat, q, last, mode, ctxDone,
          completed, result, ready, realFail, badStart, unready, watch, stalls, ints>>
Range(s) == {s[i] : i \in DOMAIN s}
Roots == {t \in Tasks : Parents[t] = <<>>}
RECURSIVE SetToSeq(_)
SetToSeq(S) == IF S = {} THEN <<>> ELSE LET x == CHOOSE x \in S : TRUE IN <<[k|->"name",t|->x]>> \o SetToSeq(S \ {x})
Off == [pc|->"none", c|->FALSE, ok|->TRUE, rp|->"off", lp|->"off"]
Init == /\ phase = [t \in Tasks |-> "pending"] /\ sfrom = [t \in Tasks |-> ""]
        /\ gen = [t \in Tasks |-> 0] /\ lock = [t \in Tasks |-> 0]
        /\ n = [t \in Tasks |-> 0] /\ runs = [t \in Tasks |-> [i \in 1..MaxRuns |-> Off]]
        /\ seat = 0 /\ q = SetToSeq(Roots) /\ last = [t \in Tasks |-> <<>>]
        /\ mode = "main" /\ ctxDone = FALSE /\ completed = FALSE /\ result = "none"
        /\ ready = [t \in Tasks |-> FALSE] /\ realFail = {} /\ badStart = {} /\ unready = {}
        /\ watch = Watch /\ stalls = Stalls /\ ints = Interrupts
Pill == [k|->"pill", t|->""]
Kids(t) == [i \in DOMAIN Children[t] |-> [k|->"child", t|->Children[t][i]]]
\* verified/phase/phase.go:8
Blocked(t) ==
  CASE phase[t] = "stalled" /\ "stall" \in Fix -> Type[t] = "job" \/ sfrom[t] = "starting"
    [] phase[t] \in {"running","stalled"} -> Type[t] = "job"
    [] phase[t] \in {"succeeded","skipped"} -> FALSE
    [] OTHER -> TRUE
Cancelled(t,i) == runs[t][i].c \/ ctxDone
Set(t,p) == /\ phase' = [phase EXCEPT ![t]=p] /\ q' = Append(q, Pill)
Go(t,i,p) == runs' = [runs EXCEPT ![t][i].pc = p]
ghost == <<badStart, unready>>
env == <<watch, stalls, ints>>
main == <<last, mode, completed, result, n>>

(* 339-568: name / childEvent *)
Dispatch(e) ==
  LET t == e.t   ps == Parents[t]
      blk == IF "blocked" \in Fix THEN \E i \in DOMAIN ps : Blocked(ps[i])
             ELSE ps # <<>> /\ Blocked(ps[Len(ps)])        \* 349-355 last one wins
      pg == [p \in Range(ps) |-> gen[p]]
      fresh == last[t] = <<>> \/ \E p \in Range(ps) : gen[p] > last[t][1][p]
      i == n[t]+1
  IN IF blk \/ (e.k = "child" /\ ~fresh) \/ i > MaxRuns
     THEN q' = Tail(q) /\ UNCHANGED <<runs, n, last, badStart, unready>>
     ELSE /\ q' = Tail(q) /\ n' = [n EXCEPT ![t] = i] /\ last' = [last EXCEPT ![t] = <<pg>>]
          /\ runs' = [runs EXCEPT ![t] = [j \in 1..MaxRuns |->
                 IF j = i THEN [Off EXCEPT !.pc = "lock"]
                 ELSE IF j = i-1 THEN [@[j] EXCEPT !.c = TRUE] ELSE @[j]]]
          /\ badStart' = badStart \cup {<<p,phase[p]>> : p \in {x \in Range(ps) : Blocked(x)}}
          /\ unready' = unready \cup {p \in Range(ps) : Type[p]="service" /\ HasReady[p]
                                         /\ phase[p] # "succeeded" /\ ~ready[p]}
(* 277-336: poison pill *)
Check ==
  LET fatal == {t \in Tasks : phase[t]="failed" /\ Policy[t]="Never"}
      complete == {t \in Tasks : \/ phase[t] \in {"succeeded","skipped"}
                                 \/ phase[t] \in {"running","stalled"} /\ Type[t]="service"
                                    /\ ("stall" \in Fix => ~Blocked(t))}
      pend == {t \in Requested : ~(t \in complete /\ Policy[t] # "Always")}
  IN /\ q' = Tail(q) /\ completed' = (completed \/ pend = {})
     /\ ctxDone' = (ctxDone \/ fatal # {} \/ pend = {})
Main == /\ mode = "main" /\ q # <<>>
        /\ IF Head(q).k = "pill"
           THEN Check /\ UNCHANGED <<runs,n,last,badStart,unready>>
           ELSE Dispatch(Head(q)) /\ UNCHANGED <<ctxDone,completed>>
        /\ UNCHANGED <<phase,sfrom,gen,lock,seat,mode,result,ready,realFail,env>>
Stop == /\ mode = "main" /\ ctxDone /\ mode' = "stop"
        /\ UNCHANGED <<phase,sfrom,gen,lock,n,runs,seat,q,last,ctxDone,completed,result,ready,realFail,ghost,env>>
AllDone == \A t \in Tasks : \A i \in 1..MaxRuns : runs[t][i].pc \in {"none","done"}
Return == /\ mode = "stop" /\ AllDone /\ mode' = "returned" /\ q' = <<>>
          /\ result' = IF \E t \in Tasks : phase[t]="failed" THEN "failed"
                       ELSE IF completed THEN "success" ELSE "stopped"
          /\ UNCHANGED <<phase,sfrom,gen,lock,n,runs,seat,last,ctxDone,completed,ready,realFail,ghost,env>>

R(t,i) ==
  LET r == runs[t][i] IN
  \/ /\ r.pc = "lock" /\ lock[t] = 0                                    \* 389-423
     /\ IF Cancelled(t,i) THEN Go(t,i,"done") /\ q' = Append(q,Pill) /\ UNCHANGED <<phase,lock>>
        ELSE Set(t,"waiting") /\ lock' = [lock EXCEPT ![t]=i] /\ Go(t,i,IF HasSema[t] THEN "sema" ELSE "begin")
     /\ UNCHANGED <<gen,seat,ready,realFail>>
  \/ /\ r.pc = "sema"                                                    \* 453-462
     /\ \/ seat = 0 /\ seat' = 1 /\ Go(t,i,"begin") /\ UNCHANGED <<phase,q>>
        \/ /\ Cancelled(t,i) /\ Set(t, IF "sema" \in Fix THEN "cancelled" ELSE "failed")
           /\ Go(t,i,"exit0") /\ UNCHANGED seat
     /\ UNCHANGED <<gen,lock,ready,realFail>>
  \/ /\ r.pc = "begin"                                                   \* 464-498, 510-514
     /\ LET early == Type[t]="service" /\ ~HasPorts[t] /\ ~("noports" \in Fix /\ HasReady[t])
        IN /\ Set(t, IF Type[t]="job" \/ early THEN "running" ELSE "starting")
           /\ runs' = [runs EXCEPT ![t][i] = [@ EXCEPT
                !.pc = IF early THEN "qc1" ELSE IF LogFail[t] THEN "logfail" ELSE "run",
                !.rp = IF HasReady[t] THEN "idle" ELSE "off", !.lp = IF HasLive[t] THEN "idle" ELSE "off"]]
     /\ ready' = [ready EXCEPT ![t]=FALSE] /\ UNCHANGED <<gen,lock,seat,realFail>>
  \/ /\ r.pc = "logfail" /\ Set(t,"failed") /\ realFail' = realFail \cup {t}   \* 511-513
     /\ runs' = [runs EXCEPT ![t][i].pc = IF "logfail" \in Fix /\ Policy[t]="Always" THEN "restart" ELSE "exit",
                             ![t][i].ok = FALSE]
     /\ UNCHANGED <<gen,lock,seat,ready>>
  \/ /\ r.pc \in {"qc1","qc2"}                                            \* 425-434
     /\ gen' = [gen EXCEPT ![t]=@+(IF "gen" \in Fix /\ r.pc="qc2" THEN 0 ELSE 1)] /\ q' = q \o Kids(t)
     /\ Go(t,i,IF r.pc="qc1" THEN "run" ELSE "exit") /\ UNCHANGED <<phase,lock,seat,ready,realFail>>
  \/ /\ r.pc = "run"                                                     \* 544-555
     /\ ready' = [ready EXCEPT ![t]=FALSE] /\ UNCHANGED <<lock,seat>>
     /\ \/ /\ Cancelled(t,i) /\ UNCHANGED <<gen,realFail>>
           /\ LET pf == "probecancel" \in Fix /\ ~ctxDone /\ r.lp = "failed"
              IN /\ Set(t, IF pf THEN "failed" ELSE "cancelled")
                 /\ runs' = [runs EXCEPT ![t][i].pc = IF pf /\ Policy[t]="Always" THEN "restart" ELSE "exit",
                                         ![t][i].ok = ~pf, ![t][i].c = ~pf]
        \/ \E o \in Outcomes[t] :
              /\ ~Cancelled(t,i)
              /\ Set(t, IF o="ok" THEN "succeeded" ELSE "failed")
              /\ gen' = [gen EXCEPT ![t]=@+(IF "gen" \in Fix /\ o="ok" THEN 1 ELSE 0)]
              /\ realFail' = IF o="ok" THEN realFail ELSE realFail \cup {t}
              /\ runs' = [runs EXCEPT ![t][i].pc="hook", ![t][i].ok=(o="ok"),
                                      ![t][i].rp = IF "stale" \in Fix THEN "off" ELSE @]
  \/ /\ r.pc = "hook"                                                    \* 558-566
     /\ Go(t,i, IF Policy[t]="Always" \/ ("onfailure" \in Fix /\ Policy[t]="OnFailure" /\ ~r.ok) THEN "restart"
                ELSE IF r.ok THEN "qc2" ELSE "exit")
     /\ UNCHANGED <<phase,gen,lock,seat,q,ready,realFail>>
  \/ /\ r.pc = "restart"                                                 \* 500-508
     /\ runs' = [runs EXCEPT ![t][i].c = TRUE, ![t][i].pc = IF r.ok THEN "qc2" ELSE "exit"]
     /\ q' = IF Cancelled(t,i) THEN q ELSE Append(q,[k|->"name",t|->t])
     /\ UNCHANGED <<phase,gen,lock,seat,ready,realFail>>
  \/ /\ r.pc \in {"exit","exit0"}                                        \* defers 391-396
     /\ lock' = [lock EXCEPT ![t]=0] /\ q' = Append(q,Pill)
     /\ seat' = IF HasSema[t] /\ r.pc="exit" THEN 0 ELSE seat
     /\ runs' = [runs EXCEPT ![t][i].pc="done", ![t][i].c=TRUE] /\ UNCHANGED <<phase,gen,ready,realFail>>
Run == \E t \in Tasks, i \in 1..MaxRuns : R(t,i) /\ UNCHANGED <<sfrom,ctxDone,main,ghost,env>>

(* probe.go:20-58 : ctx check, then dial, then callback -- three separate moments *)
P(t,i) ==
  LET r == runs[t][i] IN
  \/ /\ r.rp = "idle" /\ Cancelled(t,i) /\ runs' = [runs EXCEPT ![t][i].rp="off"] /\ UNCHANGED <<phase,gen,q,ready>>
  \/ /\ r.rp = "idle" /\ ~Cancelled(t,i) /\ r.pc = "run"
     /\ runs' = [runs EXCEPT ![t][i].rp="ok"] /\ ready' = [ready EXCEPT ![t]=TRUE] /\ UNCHANGED <<phase,gen,q>>
  \/ /\ r.rp = "ok" /\ runs' = [runs EXCEPT ![t][i].rp="off"]             \* 477-479
     /\ phase' = [phase EXCEPT ![t]="running"] /\ gen' = [gen EXCEPT ![t]=@+1]
     /\ q' = Append(q,Pill) \o Kids(t) /\ UNCHANGED ready
  \/ /\ r.lp = "idle" /\ Cancelled(t,i) /\ runs' = [runs EXCEPT ![t][i].lp="off"] /\ UNCHANGED <<phase,gen,q,ready>>
  \/ /\ r.lp = "idle" /\ ~Cancelled(t,i) /\ r.pc = "run" /\ Set(t,"failed")  \* 469
     /\ runs' = [runs EXCEPT ![t][i].lp="failing"] /\ UNCHANGED <<gen,ready>>
  \/ /\ r.lp = "failing" /\ runs' = [runs EXCEPT ![t][i].lp="failed", ![t][i].c=TRUE]   \* 470
     /\ UNCHANGED <<phase,gen,q,ready>>
Probe == \E t \in Tasks, i \in 1..MaxRuns : P(t,i) /\ UNCHANGED <<sfrom,lock,seat,realFail,ctxDone,main,ghost,env>>

Env ==
  \/ \E t \in Tasks : /\ stalls[t] > 0 /\ phase[t] \in {"starting","running"}   \* task_node.go:53
       /\ sfrom' = [sfrom EXCEPT ![t]=phase[t]] /\ phase' = [phase EXCEPT ![t]="stalled"]
       /\ stalls' = [stalls EXCEPT ![t]=@-1] /\ UNCHANGED <<q,watch,ints,ctxDone>>
  \/ \E t \in Tasks : /\ watch[t] > 0 /\ mode="main" /\ q' = Append(q,[k|->"name",t|->t])     \* 163-166
       /\ watch' = [watch EXCEPT ![t]=@-1] /\ UNCHANGED <<phase,sfrom,stalls,ints,ctxDone>>
  \/ /\ ints > 0 /\ ~ctxDone /\ ctxDone' = TRUE /\ ints' = ints-1 /\ UNCHANGED <<phase,sfrom,q,watch,stalls>>
EnvStep == Env /\ UNCHANGED <<gen,lock,seat,runs,ready,realFail,main,ghost>>
Next == Main \/ Stop \/ Return \/ Run \/ Probe \/ EnvStep
Spec == Init /\ [][Next]_vars

----------------------------------------------------------------------------
NoBlockedStart == badStart = {}
NoUnreadyStart == unready = {}
SingleRun == \A t \in Tasks : n[t] <= 1
\* a "running"/"stalled" phase means that a run is really executing
RunningIsReal == \A t \in Tasks : phase[t] \in {"running","stalled"} =>
                   \E i \in 1..MaxRuns : runs[t][i].pc \in {"qc1","run","logfail"}
NoFalseSuccess == result = "success" => realFail = {}
NoSpuriousFailure == result = "failed" => realFail # {}
Quiet == q = <<>> /\ mode = "main" /\ ~ctxDone /\ AllDone
\* kit must not wait for ever with nothing running and nothing queued
NoHang == ~Quiet \/ \E t \in Tasks : n[t] = MaxRuns
=============================================================================
