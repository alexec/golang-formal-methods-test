------------------------------- MODULE Deps -------------------------------
\* internal/run.go:339-568, task_node.go:53-130, verified/phase/phase.go, dispatch.go, probe.go.
\* Parents <<p1,p2>> of child "c". One FIFO event channel, one main loop, one goroutine per run.
EXTENDS Integers, Sequences, TLC
CONSTANTS Kind,        \* function parent -> "job" | "svcPorts" | "svcProbeNoPorts" | "svcPlain"
          MaxWatch, CanStall, FixLoop, FixStall, FixNoPorts, FixStale
Par == <<"p1", "p2">>
Ps == {"p1", "p2"}
KJobJob == [p \in Ps |-> "job"]
KSvcJob == ("p1" :> "svcPorts") @@ ("p2" :> "job")
KNoPorts == ("p1" :> "svcProbeNoPorts") @@ ("p2" :> "job")
KPlain == ("p1" :> "svcPlain") @@ ("p2" :> "svcPorts")
VARIABLES phase, wasStarting, ready, run, active, pc, inflight, gen, seen, events, watch, bad, starts
vars == <<phase, wasStarting, ready, run, active, pc, inflight, gen, seen, events, watch, bad, starts>>
IsJob(p) == Kind[p] = "job"
Probed(p) == Kind[p] \in {"svcPorts", "svcProbeNoPorts"}
Blocked(p) ==                                            \* phase.go:8-17
  CASE phase[p] \in {"running", "stalled"} ->
         IsJob(p) \/ (FixStall /\ phase[p] = "stalled" /\ wasStarting[p])
    [] phase[p] = "succeeded" -> FALSE
    [] OTHER -> TRUE
ChildBlocked == IF FixLoop THEN \E p \in Ps : Blocked(p)
                ELSE Blocked(Par[Len(Par)])              \* run.go:351: last parent wins
Init ==
  /\ phase = [p \in Ps |-> "pending"] /\ wasStarting = [p \in Ps |-> FALSE]
  /\ ready = [p \in Ps |-> FALSE]     \* ghost: current instance completed or became ready
  /\ run = [p \in Ps |-> 0] /\ active = [p \in Ps |-> 0] /\ pc = [p \in Ps |-> "idle"]
  /\ inflight = [p \in Ps |-> 0] /\ gen = [p \in Ps |-> 0]
  /\ seen = [p \in Ps |-> -1] /\ watch = 0 /\ bad = FALSE /\ starts = 0
  /\ \/ events = <<"p1", "p2">> \/ events = <<"p2", "p1">>
Dispatch ==                                              \* main loop, run.go:339-386
  /\ events # <<>> /\ events' = Tail(events)
  /\ LET e == Head(events) IN
     IF e = "c"
     THEN /\ IF ~ChildBlocked /\ (\E p \in Ps : gen[p] > seen[p])
             THEN /\ seen' = gen /\ starts' = starts + 1
                  /\ bad' = (bad \/ \E p \in Ps : ~ready[p])
             ELSE UNCHANGED <<seen, starts, bad>>
          /\ UNCHANGED run
     ELSE /\ run' = [run EXCEPT ![e] = @ + 1]            \* doCancel + new run
          /\ UNCHANGED <<seen, starts, bad>>
  /\ UNCHANGED <<phase, wasStarting, ready, active, pc, inflight, gen, watch>>
Lock(p) ==                                               \* :389, :423
  /\ pc[p] = "idle" /\ active[p] < run[p]
  /\ active' = [active EXCEPT ![p] = run[p]]
  /\ pc' = [pc EXCEPT ![p] = "waiting"] /\ phase' = [phase EXCEPT ![p] = "waiting"]
  /\ ready' = [ready EXCEPT ![p] = FALSE]
  /\ UNCHANGED <<wasStarting, run, inflight, gen, seen, events, watch, bad, starts>>
Body(p) ==                                               \* :488-498
  /\ pc[p] = "waiting"
  /\ LET direct == Kind[p] = "svcPlain" \/ (Kind[p] = "svcProbeNoPorts" /\ ~FixNoPorts) IN
     /\ phase' = [phase EXCEPT ![p] = IF direct \/ IsJob(p) THEN "running" ELSE "starting"]
     /\ ready' = [ready EXCEPT ![p] = (Kind[p] = "svcPlain")]
     /\ pc' = [pc EXCEPT ![p] = IF direct THEN "queue" ELSE "proc"]
  /\ UNCHANGED <<wasStarting, run, active, inflight, gen, seen, events, watch, bad, starts>>
Queue(p) ==                                              \* queueChildren :425-434
  /\ pc[p] \in {"queue", "queueEnd"}
  /\ gen' = [gen EXCEPT ![p] = @ + 1] /\ events' = Append(events, "c")
  /\ pc' = [pc EXCEPT ![p] = IF @ = "queue" THEN "proc" ELSE "idle"]
  /\ UNCHANGED <<phase, wasStarting, ready, run, active, inflight, seen, watch, bad, starts>>
Exit(p) ==                                               \* :544-566
  /\ pc[p] = "proc"
  /\ \/ /\ active[p] < run[p]
        /\ phase' = [phase EXCEPT ![p] = "cancelled"]
        /\ ready' = [ready EXCEPT ![p] = FALSE] /\ pc' = [pc EXCEPT ![p] = "idle"]
     \/ /\ active[p] = run[p] /\ IsJob(p)
        /\ \/ /\ phase' = [phase EXCEPT ![p] = "succeeded"]
              /\ ready' = [ready EXCEPT ![p] = TRUE] /\ pc' = [pc EXCEPT ![p] = "queueEnd"]
           \/ /\ phase' = [phase EXCEPT ![p] = "failed"]
              /\ pc' = [pc EXCEPT ![p] = "idle"] /\ UNCHANGED ready
  /\ UNCHANGED <<wasStarting, run, active, inflight, gen, seen, events, watch, bad, starts>>
Dial(p) ==                                               \* probe.go:22-43: ctx check, then dial ok
  /\ Probed(p) /\ pc[p] = "proc" /\ active[p] = run[p] /\ inflight[p] = 0
  /\ ~ready[p] /\ inflight' = [inflight EXCEPT ![p] = active[p]]
  /\ UNCHANGED <<phase, wasStarting, ready, run, active, pc, gen, seen, events, watch, bad, starts>>
Callback(p) ==                                           \* probe.go:52-53, run.go:476-479
  /\ inflight[p] # 0 /\ inflight' = [inflight EXCEPT ![p] = 0]
  /\ IF FixStale /\ inflight[p] < run[p]
     THEN UNCHANGED <<phase, ready, gen, events>>
     ELSE /\ phase' = [phase EXCEPT ![p] = "running"]
          /\ ready' = [ready EXCEPT ![p] = (inflight[p] = active[p] /\ pc[p] = "proc")]
          /\ gen' = [gen EXCEPT ![p] = @ + 1] /\ events' = Append(events, "c")
  /\ UNCHANGED <<wasStarting, run, active, pc, seen, watch, bad, starts>>
Stall(p) ==                                              \* markStalled
  /\ CanStall /\ phase[p] \in {"starting", "running"}
  /\ wasStarting' = [wasStarting EXCEPT ![p] = (phase[p] = "starting")]
  /\ phase' = [phase EXCEPT ![p] = "stalled"]
  /\ UNCHANGED <<ready, run, active, pc, inflight, gen, seen, events, watch, bad, starts>>
Watch(p) ==                                              \* file change :163-166
  /\ watch < MaxWatch /\ run[p] > 0 /\ watch' = watch + 1 /\ events' = Append(events, p)
  /\ UNCHANGED <<phase, wasStarting, ready, run, active, pc, inflight, gen, seen, bad, starts>>
Next == Dispatch \/ \E p \in Ps : Lock(p) \/ Body(p) \/ Queue(p) \/ Exit(p) \/ Dial(p)
                                  \/ Callback(p) \/ Stall(p) \/ Watch(p)
Spec == Init /\ [][Next]_vars
DepsReady == ~bad
ChildNeverStarts == starts = 0     \* reachability check: must be violated
=============================================================================
