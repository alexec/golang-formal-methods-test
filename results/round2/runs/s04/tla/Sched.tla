------------------------------- MODULE Sched -------------------------------
(* Model of the RunSubgraph main loop, task goroutine, probe goroutine and
   stall timer (internal/run.go, task_node.go, dispatch.go, probe.go).
   One action per status write / channel send / lock step.
   Fix is the set of repaired defects: {} is the code as written.          *)
EXTENDS Naturals, Sequences, FiniteSets, TLC
CONSTANTS Tasks, Parents, Service, Policy, HasPorts, HasProbe, SemTasks, Seats,
          Requested, MaxRuns, NWatch, NCrash, NStall, NFlap, NProbeFail, Fix
VARIABLES phase, prev, gen, last, events, run, n, lock, cref, avail, root,
          reason, budget, execs, realFail, badStart, lost, staleExec
vars == <<phase,prev,gen,last,events,run,n,lock,cref,avail,root,reason,budget,
          execs,realFail,badStart,lost,staleExec>>
R == 1..MaxRuns
None == [t \in Tasks |-> 99]
Kids(t) == {c \in Tasks : t \in Parents[c]}
Poison == [k |-> "poison", t |-> "-", from |-> "-"]
RECURSIVE SeqOf(_)
SeqOf(S) == IF S = {} THEN <<>> ELSE LET x == CHOOSE y \in S : TRUE
                                     IN <<x>> \o SeqOf(S \ {x})
KidEv(t) == LET s == SeqOf(Kids(t))
            IN [i \in 1..Len(s) |-> [k |-> "child", t |-> s[i], from |-> t]]
Room(m) == root \/ Len(events) + m <= 2 * Cardinality(Tasks)  \* cap = 2N; drained on shutdown
Send(s) == Room(Len(s)) /\ events' = IF root THEN events ELSE events \o s
Canc(r) == root \/ run[r].c
Blank == [t |-> "-", pc |-> "none", cont |-> "-", c |-> FALSE, hold |-> FALSE,
          pb |-> "off", succ |-> 0, ready |-> FALSE, pf |-> FALSE]
Roots == {t \in Tasks : Parents[t] = {}}

Init ==
  /\ phase = [t \in Tasks |-> "pending"] /\ prev = [t \in Tasks |-> "-"]
  /\ gen = [t \in Tasks |-> 0] /\ last = [t \in Tasks |-> None]
  /\ events = LET s == SeqOf(Roots) IN [i \in 1..Len(s) |-> [k |-> "plain", t |-> s[i], from |-> "-"]]
  /\ run = [r \in R |-> Blank] /\ n = 0
  /\ lock = [t \in Tasks |-> 0] /\ cref = [t \in Tasks |-> 0]
  /\ avail = Seats /\ root = FALSE /\ reason = "-"
  /\ budget = [w |-> NWatch, c |-> NCrash, s |-> NStall, f |-> NFlap, p |-> NProbeFail]
  /\ execs = [t \in Tasks |-> 0] /\ realFail = {} /\ badStart = FALSE
  /\ lost = FALSE /\ staleExec = FALSE

IsProbed(t) == HasProbe[t]
\* ghost: is the service really ready (its lock holder had a probe success)?
Ready(t) == IF Service[t] /\ IsProbed(t) THEN lock[t] # 0 /\ run[lock[t]].ready ELSE TRUE
\* phase.Blocked
Blocked(p) == CASE phase[p] = "running" -> ~Service[p]
                [] phase[p] = "stalled" -> ~Service[p] \/ ("stall" \in Fix /\ prev[p] = "starting")
                [] phase[p] \in {"succeeded","skipped"} -> FALSE
                [] OTHER -> TRUE

\* ==== main loop ====
Complete(t) == \/ phase[t] \in {"succeeded","skipped"}
               \/ Service[t] /\ phase[t] = "running"
               \/ Service[t] /\ phase[t] = "stalled" /\ ~("stall" \in Fix /\ prev[t] = "starting")
Pend == {t \in Requested : ~(Complete(t) /\ Policy[t] # "Always"
            /\ ("svcnever" \in Fix => phase[t] \in {"succeeded","skipped"}))}
MainPoison ==
  /\ ~root /\ events # <<>> /\ Head(events).k = "poison" /\ events' = Tail(events)
  /\ LET f == \E t \in Tasks : phase[t] = "failed" /\ Policy[t] = "Never"
     IN /\ root' = (f \/ Pend = {})
        /\ reason' = IF f THEN "failed" ELSE IF Pend = {} THEN "completed" ELSE "-"
  /\ UNCHANGED <<phase,prev,gen,last,run,n,lock,cref,avail,budget,execs,realFail,badStart,lost,staleExec>>
MainTask ==
  /\ ~root /\ events # <<>> /\ Head(events).k # "poison"
  /\ LET e == Head(events)
         t == e.t
         pg == [p \in Tasks |-> IF p \in Parents[t] THEN gen[p] ELSE 0]
         fresh == last[t] = None \/ \E p \in Parents[t] : pg[p] > last[t][p]
         blk == \E p \in Parents[t] : Blocked(p)
     IN /\ events' = Tail(events)
        /\ IF blk \/ (e.k = "child" /\ ~fresh)
           THEN /\ lost' = (lost \/ (blk /\ e.from # "-" /\ e.from \in Parents[t]
                       /\ Blocked(e.from) /\ Policy[e.from] = "Always" /\ ~Service[e.from]
                       /\ last[t] = None))
                /\ UNCHANGED <<last,run,n,badStart>>
           ELSE /\ n < MaxRuns /\ n' = n + 1
                /\ last' = [last EXCEPT ![t] = pg]
                /\ run' = [r \in R |->
                     IF r = n + 1 THEN [Blank EXCEPT !.t = t, !.pc = "lock"]
                     ELSE IF r = cref[t] \/ ("pend" \in Fix /\ run[r].t = t)
                          THEN [run[r] EXCEPT !.c = TRUE] ELSE run[r]]
                /\ badStart' = (badStart \/ \E p \in Parents[t] : ~Ready(p))
                /\ UNCHANGED lost
  /\ UNCHANGED <<phase,prev,gen,lock,cref,avail,root,reason,budget,execs,realFail,staleExec>>

\* ==== task goroutine ====
\* setNodeStatus = write the phase, then (next step) send the poison pill
St(r, ph, next, rec) ==
  /\ phase' = [phase EXCEPT ![run[r].t] = ph]
  /\ run' = [run EXCEPT ![r] = [rec EXCEPT !.pc = "poison", !.cont = next]]
Go(r, next) == run' = [run EXCEPT ![r].pc = next]
\* with Fix "order" the gen moves in the same step as the phase
G(t, up) == gen' = IF up /\ "order" \in Fix THEN [gen EXCEPT ![t] = @ + 1] ELSE gen

Lock(r) == /\ run[r].pc = "lock" /\ lock[run[r].t] = 0
           /\ lock' = [lock EXCEPT ![run[r].t] = r]
           /\ cref' = [cref EXCEPT ![run[r].t] = r]
           /\ Go(r, IF Canc(r) THEN "end" ELSE "wait")
           /\ UNCHANGED <<phase,prev,gen,last,events,n,avail,root,reason,budget,execs,realFail,badStart,lost,staleExec>>
Wait(r) == /\ run[r].pc = "wait"
           /\ St(r, "waiting", IF run[r].t \in SemTasks THEN "acq" ELSE "body", run[r])
           /\ UNCHANGED <<prev,gen,last,events,n,lock,cref,avail,root,reason,budget,execs,realFail,badStart,lost,staleExec>>
PoisonSend(r) ==
           /\ run[r].pc = "poison" /\ Send(<<Poison>>) /\ Go(r, run[r].cont)
           /\ UNCHANGED <<phase,prev,gen,last,n,lock,cref,avail,root,reason,budget,execs,realFail,badStart,lost,staleExec>>
Acq(r) == /\ run[r].pc = "acq"
          /\ \/ /\ ~Canc(r) /\ avail > 0 /\ avail' = avail - 1
                /\ run' = [run EXCEPT ![r].pc = "body", ![r].hold = TRUE] /\ UNCHANGED phase
             \/ /\ Canc(r) /\ UNCHANGED avail
                /\ St(r, IF "semfail" \in Fix THEN "cancelled" ELSE "failed", "end", run[r])
          /\ UNCHANGED <<prev,gen,last,events,n,lock,cref,root,reason,budget,execs,realFail,badStart,lost,staleExec>>
Body(r) ==
  /\ run[r].pc = "body"
  /\ LET t == run[r].t
         rec == [run[r] EXCEPT !.pb = IF IsProbed(t) THEN "idle" ELSE "off"]
         waits == HasPorts[t] \/ ("probe" \in Fix /\ IsProbed(t))
     IN IF Service[t] /\ waits THEN St(r, "starting", "exec", rec) /\ G(t, FALSE)
        ELSE IF Service[t] THEN St(r, "running", "gen1", rec) /\ G(t, TRUE)
        ELSE St(r, "running", "exec", rec) /\ G(t, FALSE)
  /\ UNCHANGED <<prev,last,events,n,lock,cref,avail,root,reason,budget,execs,realFail,badStart,lost,staleExec>>
\* queueChildren
Gen(r, a, b) ==
           /\ run[r].pc = a /\ Go(r, b)
           /\ gen' = IF "order" \in Fix THEN gen ELSE [gen EXCEPT ![run[r].t] = @ + 1]
           /\ UNCHANGED <<phase,prev,last,events,n,lock,cref,avail,root,reason,budget,execs,realFail,badStart,lost,staleExec>>
Queue(r, a, b) ==
           /\ run[r].pc = a /\ Send(KidEv(run[r].t)) /\ Go(r, b)
           /\ UNCHANGED <<phase,prev,gen,last,n,lock,cref,avail,root,reason,budget,execs,realFail,badStart,lost,staleExec>>
Exec(r) ==
           /\ run[r].pc = "exec" /\ Go(r, "proc")
           /\ execs' = IF Canc(r) THEN execs ELSE [execs EXCEPT ![run[r].t] = @ + 1]
           /\ staleExec' = (staleExec \/ (~Canc(r) /\ \E q \in R : q > r /\ run[q].t = run[r].t))
           /\ UNCHANGED <<phase,prev,gen,last,events,n,lock,cref,avail,root,reason,budget,realFail,badStart,lost>>
AfterOk(t) == IF "restart" \in Fix THEN "gen2" ELSE IF Policy[t] = "Always" THEN "rst2" ELSE "gen2"
Proc(r) ==
  /\ run[r].pc = "proc"
  /\ LET t == run[r].t
         rel == [run[r] EXCEPT !.hold = FALSE]
     IN \/ /\ Canc(r)       \* run.go:535, returns before the Release on line 541
           /\ IF "sem" \in Fix /\ run[r].hold THEN avail' = avail + 1 ELSE UNCHANGED avail
           /\ St(r, "cancelled", IF "live" \in Fix /\ run[r].pf /\ ~root /\ Policy[t] # "Never" THEN "rstp" ELSE "end",
                 IF "sem" \in Fix THEN rel ELSE run[r])
           /\ UNCHANGED <<budget,realFail>> /\ G(t, FALSE)
        \/ /\ ~Canc(r) /\ ~Service[t]
           /\ avail' = IF run[r].hold THEN avail + 1 ELSE avail
           /\ St(r, "succeeded", AfterOk(t), rel) /\ G(t, TRUE)
           /\ UNCHANGED <<budget,realFail>>
        \/ /\ ~Canc(r) /\ budget.c > 0 /\ budget' = [budget EXCEPT !.c = @ - 1]
           /\ avail' = IF run[r].hold THEN avail + 1 ELSE avail
           /\ realFail' = realFail \cup {t}
           /\ St(r, "failed", IF Policy[t] = "Never" THEN "end" ELSE "rst1", rel) /\ G(t, FALSE)
  /\ UNCHANGED <<prev,last,events,n,lock,cref,root,reason,execs,badStart,lost,staleExec>>
\* restart(): blocks this goroutine for 3 s, then cancel() and re-queue
Restart(r, a, b) ==
  /\ run[r].pc = a
  /\ \/ Canc(r) /\ a # "rstp" /\ Go(r, b) /\ UNCHANGED events
     \/ /\ ~Canc(r) \/ a = "rstp"
        /\ Send(<<[k |-> "plain", t |-> run[r].t, from |-> "-"]>>)
        /\ run' = [run EXCEPT ![r].pc = b, ![r].c = TRUE]
  /\ UNCHANGED <<phase,prev,gen,last,n,lock,cref,avail,root,reason,budget,execs,realFail,badStart,lost,staleExec>>
End(r) == /\ run[r].pc = "end" /\ Send(<<Poison>>)
          /\ lock' = [lock EXCEPT ![run[r].t] = 0]
          /\ run' = [run EXCEPT ![r].pc = "done", ![r].c = TRUE]
          /\ UNCHANGED <<phase,prev,gen,last,n,cref,avail,root,reason,budget,execs,realFail,badStart,lost,staleExec>>

\* ==== probe goroutine ====
Dial(r) ==
  /\ run[r].pb = "idle"
  /\ \/ /\ Canc(r) /\ run' = [run EXCEPT ![r].pb = "off"] /\ UNCHANGED budget
     \/ /\ ~Canc(r) /\ run[r].pc = "proc" /\ run[r].succ < 1    \* success == threshold(1)
        /\ run' = [run EXCEPT ![r].pb = "cb", ![r].succ = 1] /\ UNCHANGED budget
     \/ /\ ~Canc(r) /\ run[r].pc = "proc" /\ budget.f > 0 /\ run[r].succ = 1 /\ "flap" \notin Fix
        /\ budget' = [budget EXCEPT !.f = @ - 1]                \* one failed dial resets successes
        /\ run' = [run EXCEPT ![r].succ = 0]
     \/ /\ ~Canc(r) /\ run[r].pc = "proc" /\ budget.p > 0       \* failure threshold reached
        /\ budget' = [budget EXCEPT !.p = @ - 1] /\ run' = [run EXCEPT ![r].pb = "bad"]
  /\ UNCHANGED <<phase,prev,gen,last,events,n,lock,cref,avail,root,reason,execs,realFail,badStart,lost,staleExec>>
Callback(r) ==
  LET t == run[r].t IN
  \/ /\ run[r].pb = "cb"
     /\ IF "stale" \in Fix /\ (Canc(r) \/ run[r].pc # "proc")
        THEN run' = [run EXCEPT ![r].pb = "off"] /\ UNCHANGED <<phase,gen>>
        ELSE /\ phase' = [phase EXCEPT ![t] = "running"] /\ G(t, TRUE)
             /\ run' = [run EXCEPT ![r].pb = "cbP", ![r].ready = TRUE]
     /\ UNCHANGED <<events,realFail>>
  \/ /\ run[r].pb = "cbP" /\ Send(<<Poison>>) /\ run' = [run EXCEPT ![r].pb = "cbG"]
     /\ UNCHANGED <<phase,gen,realFail>>
  \/ /\ run[r].pb = "cbG" /\ gen' = IF "order" \in Fix THEN gen ELSE [gen EXCEPT ![t] = @ + 1]
     /\ run' = [run EXCEPT ![r].pb = "cbQ"] /\ UNCHANGED <<phase,events,realFail>>
  \/ /\ run[r].pb = "cbQ" /\ Send(KidEv(t)) /\ run' = [run EXCEPT ![r].pb = "idle"]
     /\ UNCHANGED <<phase,gen,realFail>>
  \/ /\ run[r].pb = "bad" /\ phase' = [phase EXCEPT ![t] = "failed"] /\ realFail' = realFail \cup {t}
     /\ run' = [run EXCEPT ![r].pb = "badP"] /\ UNCHANGED <<gen,events>>
  \/ /\ run[r].pb = "badP" /\ Send(<<Poison>>)
     /\ run' = [run EXCEPT ![r].pb = "off", ![r].c = TRUE, ![r].pf = TRUE]
     /\ UNCHANGED <<phase,gen,realFail>>
ProbeCb(r) == Callback(r) /\ UNCHANGED <<prev,last,n,lock,cref,avail,root,reason,budget,execs,badStart,lost,staleExec>>

\* ==== environment ====
Stall(t) == /\ budget.s > 0 /\ phase[t] \in {"starting","running"}
            /\ budget' = [budget EXCEPT !.s = @ - 1]
            /\ prev' = [prev EXCEPT ![t] = phase[t]] /\ phase' = [phase EXCEPT ![t] = "stalled"]
            /\ UNCHANGED <<gen,last,events,run,n,lock,cref,avail,root,reason,execs,realFail,badStart,lost,staleExec>>
\* unstall(): the message is "<phase> with no output for ...", so HasSuffix(.., "starting") is never true
Output(r) == /\ run[r].pc = "proc" /\ phase[run[r].t] = "stalled" /\ Send(<<Poison>>)
            /\ phase' = [phase EXCEPT ![run[r].t] = IF "unstall" \in Fix THEN prev[run[r].t] ELSE "running"]
            /\ UNCHANGED <<prev,gen,last,run,n,lock,cref,avail,root,reason,budget,execs,realFail,badStart,lost,staleExec>>
Watch(t) == /\ budget.w > 0 /\ ~root /\ n > 0 /\ budget' = [budget EXCEPT !.w = @ - 1]
            /\ Send(<<[k |-> "plain", t |-> t, from |-> "-"]>>)
            /\ UNCHANGED <<phase,prev,gen,last,run,n,lock,cref,avail,root,reason,execs,realFail,badStart,lost,staleExec>>

Next == \/ MainPoison \/ MainTask
        \/ \E r \in R : \/ Lock(r) \/ Wait(r) \/ PoisonSend(r) \/ Acq(r) \/ Body(r)
                        \/ Gen(r,"gen1","q1") \/ Queue(r,"q1","exec")
                        \/ Exec(r) \/ Proc(r) \/ Restart(r,"rst1","end") \/ Restart(r,"rst2","gen2")
                        \/ Gen(r,"gen2","q2")
                        \/ Queue(r,"q2", IF "restart" \in Fix /\ Policy[run[r].t] = "Always" THEN "rst1" ELSE "end")
                        \/ Restart(r,"rstp","end") \/ End(r) \/ Dial(r) \/ ProbeCb(r) \/ Output(r)
        \/ \E t \in Tasks : Stall(t) \/ Watch(t)
Spec == Init /\ [][Next]_vars

\* ==== properties ====
NoSemLeak == \A r \in R : run[r].pc = "done" => ~run[r].hold
OnlyRealFailureExits == reason = "failed" => realFail # {}
OneExec == \A t \in Tasks : execs[t] <= 1
ParentsReady == ~badStart
RunningMeansReady == \A t \in Tasks : phase[t] = "running" /\ Service[t] => Ready(t)
NoLostChild == ~lost
Quiet == ~root /\ events = <<>> /\ \A r \in R : run[r].pc \in {"none","done"} /\ run[r].pb = "off"
AlwaysRestarted == Quiet => \A t \in Tasks : Policy[t] = "Always" => phase[t] \notin {"failed","cancelled"}
CompletedMeansDone == reason = "completed" => \A r \in R : run[r].t \in Requested => run[r].pc \notin {"exec","proc"} \/ run[r].c
NoStaleExec == ~staleExec
=============================================================================
