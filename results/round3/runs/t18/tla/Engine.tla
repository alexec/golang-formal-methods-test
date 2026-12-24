------------------------------- MODULE Engine -------------------------------
(* Model of internal/run.go RunSubgraph main loop + task goroutines, probe.go
   probeLoop, dispatch.go and task_node.go. Each goroutine is a thread with a
   program (sequence of atomic ops); every channel send is its own op and
   blocks when the bounded FIFO `ev` is full. Fix = set of candidate repairs. *)
EXTENDS Integers, Sequences, FiniteSets
CONSTANTS Tasks, Parents, Children, Typ, Ports, RProbe, LProbe, Policy, Sema,
          Out,       \* Out[t]: subset of {"ok","fail"}: how the process may exit by itself
          POut,      \* POut[t]: outcomes a probe may report, subset of {"ok","fail"}
          Edits,     \* Edits[t]: number of watched-file events
          Stall,     \* may stall timers fire
          Requested, Cap, MaxRuns, Seats, Prompt, Fix
VARIABLES ev, phase, gen, last, seen, thr, canc, cur, lock, ctxDone, completed,
          mpc, mtask, edits, starts, semUsed, sfrom, readyOK, procFail, procOK, alive
vars == <<ev,phase,gen,last,seen,thr,canc,cur,lock,ctxDone,completed,mpc,mtask,
          edits,starts,semUsed,sfrom,readyOK,procFail,procOK,alive>>
Pill == <<"pill","">>
Max(S) == CHOOSE x \in S : \A y \in S : y <= x
S(p) == << <<"st",p>>, <<"pill">> >>
RECURSIVE Ch(_)
Ch(cs) == IF cs = <<>> THEN <<>> ELSE << <<"child",Head(cs)>> >> \o Ch(Tail(cs))
Q(t) == << <<"gen">> >> \o Ch(Children[t])
End == << <<"unlock">>, <<"pill">>, <<"cancel">> >>
Sem(t) == IF Sema[t] THEN S("waiting") \o << <<"acq">> >> \o S("waiting") ELSE <<>>
Rel(t) == IF Sema[t] THEN << <<"rel">> >> ELSE <<>>
Start(t) == S("waiting") \o Sem(t)
   \o (IF LProbe[t] THEN << <<"spawn","live">> >> ELSE <<>>)
   \o (IF RProbe[t] \/ Ports[t] THEN << <<"spawn","ready">> >> ELSE <<>>)
   \o (IF Typ[t] = "Service"
       THEN IF Ports[t] \/ ("readyNoPorts" \in Fix /\ RProbe[t]) THEN S("starting") ELSE S("running") \o Q(t)
       ELSE S("running"))
   \o << <<"exec">>, <<"proc">> >>
Init == /\ ev \in {s \in [1..Cardinality({t \in Tasks : Parents[t]={}}) -> {<<"run",t>> : t \in {u \in Tasks : Parents[u]={}}}] :
                     \A i,j \in DOMAIN s : i # j => s[i] # s[j]}
        /\ phase = [t \in Tasks |-> "pending"] /\ gen = [t \in Tasks |-> 0]
        /\ last = [t \in Tasks |-> -1] /\ seen = [t \in Tasks |-> [p \in Parents[t] |-> <<-1,-1>>]]
        /\ thr = <<>> /\ canc = <<>> /\ cur = [t \in Tasks |-> 0]
        /\ lock = [t \in Tasks |-> 0] /\ ctxDone = FALSE /\ completed = FALSE
        /\ mpc = "recv" /\ mtask = "" /\ edits = Edits
        /\ starts = [t \in Tasks |-> 0] /\ semUsed = 0 /\ sfrom = [t \in Tasks |-> ""]
        /\ readyOK = [t \in Tasks |-> FALSE] /\ procFail = {} /\ procOK = {} /\ alive = {}
Blocked(p) == CASE phase[p] = "running" -> Typ[p]="Job"
                [] phase[p] = "stalled" -> Typ[p]="Job" \/ ("stall" \in Fix /\ sfrom[p]="starting")
                [] phase[p] \in {"succeeded","skipped"} -> FALSE
                [] OTHER -> TRUE
Newest(t) == Max({0} \cup {gen[p] : p \in Parents[t]})
Fresh(t) == IF "gens" \in Fix THEN \E p \in Parents[t] : gen[p] > seen[t][p][1]
            ELSE last[t] = -1 \/ Newest(t) > last[t]
Complete(t) == phase[t] \in {"succeeded","skipped"} \/ (phase[t] \in {"running","stalled"} /\ Typ[t]="Service")
NoPending == \A t \in Requested : Complete(t) /\ Policy[t] # "Always"
                 /\ ("svcExit" \in Fix => phase[t] \in {"succeeded","skipped"})
C(i) == canc[thr[i].run] \/ ctxDone

MainPill == /\ mpc="recv" /\ ~ctxDone /\ ev # <<>> /\ Head(ev)=Pill
  /\ ev' = Tail(ev)
  /\ completed' = (completed \/ NoPending)
  /\ ctxDone' = (NoPending \/ \E t \in Tasks : phase[t]="failed" /\ Policy[t]="Never")
  /\ UNCHANGED <<phase,gen,last,seen,thr,canc,cur,lock,mpc,mtask,edits,starts,semUsed,sfrom,readyOK,procFail,procOK,alive>>
MainTask == /\ mpc="recv" /\ ~ctxDone /\ ev # <<>> /\ Head(ev) # Pill
  /\ LET k == Head(ev)[1]  t == Head(ev)[2]
         drop == (\E p \in Parents[t] : Blocked(p)) \/ (k="child" /\ ~Fresh(t)) IN
     \/ (drop /\ UNCHANGED <<phase,last,seen,canc,mpc,mtask>>)
     \/ (~drop
          /\ last' = [last EXCEPT ![t]=Newest(t)]
          /\ seen' = [seen EXCEPT ![t]=[p \in Parents[t] |-> <<gen[p],starts[p]>>]]
          /\ canc' = (IF cur[t]=0 THEN canc ELSE [canc EXCEPT ![cur[t]]=TRUE])
          /\ phase' = [phase EXCEPT ![t]="waiting"]
          /\ mpc' = "send" /\ mtask' = t)
  /\ ev' = Tail(ev)
  /\ UNCHANGED <<gen,thr,cur,lock,ctxDone,completed,edits,starts,semUsed,sfrom,readyOK,procFail,procOK,alive>>
\* events <- poisonPill at run.go:386, then the goroutine is started
MainSend == /\ mpc="send" /\ Len(ev) < Cap
  /\ ev' = Append(ev,Pill) /\ mpc'="recv" /\ mtask'=""
  /\ canc' = Append(canc,FALSE)
  /\ thr' = Append(thr,[t |-> mtask, run |-> Len(canc)+1, prog |-> << <<"lock">> >>])
  /\ cur' = [cur EXCEPT ![mtask]=Len(canc)+1]
  /\ UNCHANGED <<phase,gen,last,seen,lock,ctxDone,completed,edits,starts,semUsed,sfrom,readyOK,procFail,procOK,alive>>
Drain == /\ ctxDone /\ mpc="recv" /\ ev # <<>> /\ ev'=Tail(ev)
  /\ UNCHANGED <<phase,gen,last,seen,thr,canc,cur,lock,ctxDone,completed,mpc,mtask,edits,starts,semUsed,sfrom,readyOK,procFail,procOK,alive>>

Go(i,p) == thr' = [thr EXCEPT ![i].prog = p]
Stale(i) == "stale" \in Fix /\ C(i)
Step(i) == LET th == thr[i]  t == th.t  op == Head(th.prog)  r == Tail(th.prog)  k == op[1] IN
  /\ th.prog # <<>>
  /\ \/ /\ k="lock" /\ lock[t]=0 /\ lock'=[lock EXCEPT ![t]=th.run]
        /\ Go(i, IF C(i) THEN End ELSE Start(t))
        /\ UNCHANGED <<ev,phase,gen,canc,starts,semUsed,readyOK,procFail,procOK,alive>>
     \/ /\ k="unlock" /\ lock'=[lock EXCEPT ![t]=0] /\ Go(i,r)
        /\ UNCHANGED <<ev,phase,gen,canc,starts,semUsed,readyOK,procFail,procOK,alive>>
     \/ /\ k="st" /\ Go(i,r) /\ phase' = IF Stale(i) THEN phase ELSE [phase EXCEPT ![t]=op[2]]
        /\ UNCHANGED <<ev,gen,canc,lock,starts,semUsed,readyOK,procFail,procOK,alive>>
     \/ /\ k \in {"pill","child","run"} /\ Len(ev)<Cap /\ Go(i,r)
        /\ ev' = Append(ev, IF k="pill" THEN Pill ELSE <<k,op[2]>>)
        /\ UNCHANGED <<phase,gen,canc,lock,starts,semUsed,readyOK,procFail,procOK,alive>>
     \/ /\ k="gen" /\ Go(i,r) /\ gen'=[gen EXCEPT ![t]=@+1]
        /\ UNCHANGED <<ev,phase,canc,lock,starts,semUsed,readyOK,procFail,procOK,alive>>
     \/ /\ k="cancel" /\ Go(i,r) /\ canc'=[canc EXCEPT ![th.run]=TRUE]
        /\ UNCHANGED <<ev,phase,gen,lock,starts,semUsed,readyOK,procFail,procOK,alive>>
     \/ /\ k="acq" /\ \/ C(i) /\ Go(i, S(IF "semCancel" \in Fix THEN "cancelled" ELSE "failed") \o End) /\ UNCHANGED semUsed
                      \/ ~C(i) /\ semUsed<Seats /\ semUsed'=semUsed+1 /\ Go(i,r)
        /\ UNCHANGED <<ev,phase,gen,canc,lock,starts,readyOK,procFail,procOK,alive>>
     \/ /\ k="rel" /\ semUsed'=semUsed-1 /\ Go(i,r)
        /\ UNCHANGED <<ev,phase,gen,canc,lock,starts,readyOK,procFail,procOK,alive>>
     \/ /\ k="spawn" /\ thr' = Append([thr EXCEPT ![i].prog=r],[t|->t,run|->th.run,prog|-> << <<"loop",op[2]>> >>])
        /\ UNCHANGED <<ev,phase,gen,canc,lock,starts,semUsed,readyOK,procFail,procOK,alive>>
     \* probeLoop: ctx is tested, then sleep + dial, then callback without a new test
     \/ /\ k="loop" /\ Go(i, IF C(i) THEN <<>> ELSE << <<"fire",op[2]>> >>)
        /\ UNCHANGED <<ev,phase,gen,canc,lock,starts,semUsed,readyOK,procFail,procOK,alive>>
     \/ /\ k="fire" /\ \E o \in POut[t] :
             IF Stale(i) THEN Go(i,<<>>) /\ UNCHANGED <<readyOK,procFail>>
             ELSE IF o="fail" THEN Go(i, S("failed") \o << <<"cancel">> >>)
                    /\ procFail' = procFail \cup {<<th.run,"probe",th.run \in procOK>>} /\ UNCHANGED readyOK
             ELSE Go(i, IF op[2]="ready" THEN S("running") \o Q(t) ELSE <<>>)
                    /\ readyOK' = [readyOK EXCEPT ![t] = @ \/ op[2]="ready"] /\ UNCHANGED procFail
        /\ UNCHANGED <<ev,phase,gen,canc,lock,starts,semUsed,procOK,alive>>
     \/ /\ k="exec" /\ Go(i,r) /\ starts'=[starts EXCEPT ![t]=@+1] /\ alive'=alive \cup {th.run}
        /\ UNCHANGED <<ev,phase,gen,canc,lock,semUsed,readyOK,procFail,procOK>>
     \/ /\ k="proc" /\ alive'=alive \ {th.run}
        /\ \/ C(i) /\ Go(i, << <<"chk","fail">> >>) /\ UNCHANGED <<procFail,procOK>>
           \/ /\ ~C(i) /\ (Prompt => ev = <<>> /\ mpc="recv")
              /\ \E o \in Out[t] : /\ Go(i, << <<"chk",o>> >>)
                    /\ procFail' = (IF o="fail" THEN procFail \cup {<<th.run,"proc",FALSE>>} ELSE procFail)
                    /\ procOK' = (IF o="ok" THEN procOK \cup {th.run} ELSE procOK)
        /\ UNCHANGED <<ev,phase,gen,canc,lock,starts,semUsed,readyOK>>
     \/ /\ k="chk"
        /\ LET pf == \E x \in procFail : x[1]=th.run /\ x[2]="probe"
               rs == << <<"restart">> >> IN
           Go(i, IF C(i) THEN IF "probeRestart" \in Fix /\ pf
                              THEN S("failed") \o Rel(t) \o (IF Policy[t]#"Never" /\ ~ctxDone THEN << <<"run",t>> >> ELSE <<>>) \o End
                              ELSE S("cancelled") \o Rel(t) \o End
             ELSE IF op[2]="fail" THEN S("failed") \o (IF Policy[t]#"Never" THEN rs ELSE <<>>) \o Rel(t) \o End
             ELSE S("succeeded") \o (IF "queueFirst" \in Fix THEN Q(t) \o (IF Policy[t]="Always" THEN rs ELSE <<>>)
                                     ELSE (IF Policy[t]="Always" THEN rs ELSE <<>>) \o Q(t)) \o Rel(t) \o End)
        /\ UNCHANGED <<ev,phase,gen,canc,lock,starts,semUsed,readyOK,procFail,procOK,alive>>
     \* the 3 s timer: with Prompt the main loop is idle before it fires
     \/ /\ k="restart" /\ (C(i) \/ ~Prompt \/ (ev = <<>> /\ mpc="recv"))
        /\ IF C(i) THEN Go(i,r) /\ UNCHANGED canc
           ELSE canc'=[canc EXCEPT ![th.run]=TRUE] /\ Go(i, << <<"run",t>> >> \o r)
        /\ UNCHANGED <<ev,phase,gen,lock,starts,semUsed,readyOK,procFail,procOK,alive>>
  /\ UNCHANGED <<last,seen,cur,ctxDone,completed,mpc,mtask,edits,sfrom>>
ProcIdle(i) == IF thr[i].prog = <<>> THEN TRUE ELSE
     (Head(thr[i].prog)[1]="proc" /\ ~C(i) /\ Out[thr[i].t]={})
  \/ (Head(thr[i].prog)[1]="fire" /\ POut[thr[i].t]={})
Quiet == ev = <<>> /\ mpc="recv" /\ ~ctxDone /\ \A i \in DOMAIN thr : ProcIdle(i)
Watch(t) == /\ edits[t]>0 /\ starts[t]+(IF phase[t]="waiting" THEN 1 ELSE 0) > 0 /\ Len(ev)<Cap /\ ~ctxDone /\ ("quietEdits" \in Fix => Quiet)
  /\ ev'=Append(ev,<<"run",t>>) /\ edits'=[edits EXCEPT ![t]=@-1]
  /\ UNCHANGED <<phase,gen,last,seen,thr,canc,cur,lock,ctxDone,completed,mpc,mtask,starts,semUsed,sfrom,readyOK,procFail,procOK,alive>>
StallT(t) == /\ Stall /\ phase[t] \in {"starting","running"}
  /\ sfrom'=[sfrom EXCEPT ![t]=phase[t]] /\ phase'=[phase EXCEPT ![t]="stalled"]
  /\ UNCHANGED <<ev,gen,last,seen,thr,canc,cur,lock,ctxDone,completed,mpc,mtask,edits,starts,semUsed,readyOK,procFail,procOK,alive>>
Next == MainPill \/ MainTask \/ MainSend \/ Drain \/ (\E i \in DOMAIN thr : Step(i))
        \/ (\E t \in Tasks : Watch(t) \/ StallT(t))
Spec == Init /\ [][Next]_vars
Bound == Len(canc) <= MaxRuns
-----------------------------------------------------------------------------
\* I1 the only consumer never blocks on its own full channel (would be permanent)
MainNotStuck == ~(mpc="send" /\ Len(ev)=Cap)
\* I2 at rest each unblocked child was dispatched after the newest process start of EVERY parent
ChildUpToDate == Quiet => \A t \in Tasks :
    (Parents[t]#{} /\ \A p \in Parents[t] : ~Blocked(p)) => \A p \in Parents[t] : seen[t][p][2]=starts[p]
\* I3 (reachability probe) dependants never start
NoChildStart == \A t \in Tasks : Parents[t]#{} => starts[t]=0
\* I4 a restartable task whose probe failed is not left stopped
Restarted == Quiet => \A t \in Tasks : phase[t]="cancelled" => Policy[t]="Never"
\* I5 a failed probe of a Never task is reported as failure
FailureKept == (Quiet \/ (ctxDone /\ \A i \in DOMAIN thr : thr[i].prog = <<>>)) =>
    ((procFail#{}) => \E t \in Tasks : phase[t]="failed")
\* I6 the graph does not stop or report failure if nothing failed
NoFalseFailure == (procFail={} ) => \A t \in Tasks : phase[t]#"failed"
NoFalseStop == (ctxDone /\ ~completed) => procFail#{}
\* I7 dependants start only after the readiness probe of each probed parent
ReadyFirst == \A t \in Tasks : starts[t]>0 => \A p \in Parents[t] : (RProbe[p]\/Ports[p]) => readyOK[p]
\* I8 one start of the child for one run of the parent
SingleStart == \A t \in Tasks : (Parents[t]#{} /\ \A p \in Parents[t] : starts[p]<=1) => starts[t]<=1
\* I9 graph completion does not kill a live service
ServiceKept == completed => \A i \in DOMAIN thr : Typ[thr[i].t]="Service" => thr[i].run \notin alive
\* I10 a probe result that comes after a clean exit does not make the task failed
NoLateProbe == \A x \in procFail : ~x[3]
\* I11 graph completion does not drop a re-run that was already dispatched
NoLostRerun == completed => \A i \in DOMAIN thr : canc[thr[i].run] \/ thr[i].prog # << <<"lock">> >>
=============================================================================
