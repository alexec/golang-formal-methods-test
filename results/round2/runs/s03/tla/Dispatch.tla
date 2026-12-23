------------------------------ MODULE Dispatch ------------------------------
\* Main-loop dispatch of child c with Parents <<a,b>> (run.go:339-381, queueChildren
\* run.go:425-434, dispatch.go, phase.go). b is always a job; a is KindA.
\* Main-loop handling of one event is atomic: that is one of the real schedules.
EXTENDS Naturals, Sequences
CONSTANTS KindA,      \* "job" | "svcPorts" | "svcProbeOnly"
          AllowStall, FixBlocked, FixGen, FixStall, FixNoPorts
VARIABLES phase, gen, pc, ev, last, starts, ready, early, stalledFrom
vars == <<phase, gen, pc, ev, last, starts, ready, early, stalledFrom>>
P == {"a","b"}
Order == <<"a","b">>
Kind(t) == IF t = "a" THEN KindA ELSE "job"
Init == /\ phase = [t \in P |-> "pending"] /\ gen = [t \in P |-> 0]
        /\ pc = [t \in P |-> "idle"] /\ ev = <<"a","b">>
        /\ last = <<>> /\ starts = 0 /\ ready = [t \in P |-> FALSE]
        /\ early = FALSE /\ stalledFrom = "none"
BlockedP(t) ==
  CASE phase[t] = "running" -> Kind(t) = "job"
    [] phase[t] = "stalled" -> Kind(t) = "job" \/ (FixStall /\ stalledFrom = "starting")
    [] phase[t] \in {"succeeded","skipped"} -> FALSE
    [] OTHER -> TRUE
Blocked == IF FixBlocked THEN \E t \in P : BlockedP(t)
           ELSE BlockedP(Order[Len(Order)])       \* line 351: last write wins
Fresh == last = <<>> \/ \E t \in P : gen[t] > last[1][t]
Main ==
  /\ ev # <<>> /\ ev' = Tail(ev)
  /\ IF Head(ev) \in P
     THEN LET t == Head(ev) IN
          /\ pc' = [pc EXCEPT ![t] = "run"]
          /\ UNCHANGED <<phase,gen,last,starts,ready,early,stalledFrom>>
     ELSE /\ IF ~Blocked /\ Fresh
             THEN /\ last' = <<gen>> /\ starts' = starts + 1
                  /\ early' = (early \/ \E t \in P : ~ready[t])
             ELSE UNCHANGED <<last,starts,early>>
          /\ UNCHANGED <<phase,gen,pc,ready,stalledFrom>>
SetPhase(t, ph, next, bump) ==
  /\ phase' = [phase EXCEPT ![t] = ph]
  /\ pc' = [pc EXCEPT ![t] = next]
  /\ gen' = IF bump /\ FixGen THEN [gen EXCEPT ![t] = @ + 1] ELSE gen
JobDone(t) == /\ Kind(t) = "job" /\ pc[t] = "run"
              /\ SetPhase(t,"succeeded","gen",TRUE)
              /\ ready' = [ready EXCEPT ![t] = TRUE]
              /\ UNCHANGED <<ev,last,starts,early,stalledFrom>>
JobRun(t) == /\ Kind(t) = "job" /\ pc[t] = "run" /\ phase[t] = "pending"
             /\ SetPhase(t,"running","run",FALSE)
             /\ UNCHANGED <<ev,last,starts,ready,early,stalledFrom>>
SvcStart(t) == /\ Kind(t) # "job" /\ pc[t] = "run"
               /\ IF Kind(t) = "svcProbeOnly" /\ ~FixNoPorts
                  THEN SetPhase(t,"running","gen",TRUE)      \* line 492-493
                  ELSE SetPhase(t,"starting","probing",FALSE)
               /\ UNCHANGED <<ev,last,starts,ready,early,stalledFrom>>
Probe(t) == /\ pc[t] = "probing" /\ SetPhase(t,"running","gen",TRUE)
            /\ ready' = [ready EXCEPT ![t] = TRUE]
            /\ UNCHANGED <<ev,last,starts,early,stalledFrom>>
Stall(t) == /\ AllowStall /\ Kind(t) # "job" /\ phase[t] \in {"starting","running"}
            /\ stalledFrom' = phase[t] /\ phase' = [phase EXCEPT ![t] = "stalled"]
            /\ UNCHANGED <<gen,pc,ev,last,starts,ready,early>>
NextGen(t) == /\ pc[t] = "gen" /\ pc' = [pc EXCEPT ![t] = "send"]
              /\ gen' = IF FixGen THEN gen ELSE [gen EXCEPT ![t] = @ + 1]
              /\ UNCHANGED <<phase,ev,last,starts,ready,early,stalledFrom>>
Send(t) == /\ pc[t] = "send" /\ ev' = Append(ev,"c")
           /\ pc' = [pc EXCEPT ![t] = IF Kind(t) # "job" /\ ~ready[t] THEN "probing" ELSE "done"]
           /\ UNCHANGED <<phase,gen,last,starts,ready,early,stalledFrom>>
Next == Main \/ \E t \in P : JobRun(t) \/ JobDone(t) \/ SvcStart(t) \/ Probe(t)
                               \/ Stall(t) \/ NextGen(t) \/ Send(t)
Spec == Init /\ [][Next]_vars
NoEarlyStart == ~early      \* c starts only after both parents are really done/ready
NoDuplicate  == starts <= 1 \* each parent becomes ready once, so c runs once
=============================================================================
