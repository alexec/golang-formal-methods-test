---- MODULE Diamond ----
\* Parents A,B (jobs) of C. run.go:341-363 (main), 415-424 + 552-556 (parent), dispatch.go.
EXTENDS Naturals, Sequences
CONSTANT Fixed      \* TRUE: gen is incremented before the phase becomes visible
P == {"A","B"}
VARIABLES pc, phase, gen, q, seen, runs
vars == <<pc,phase,gen,q,seen,runs>>
Init ==
  /\ pc = [p \in P |-> "run"] /\ phase = [p \in P |-> "running"]
  /\ gen = [p \in P |-> 0] /\ q = <<>> /\ seen = <<>> /\ runs = 0
SetPhase(p) ==
  /\ pc[p] = (IF Fixed THEN "phase" ELSE "run")
  /\ phase' = [phase EXCEPT ![p] = "succeeded"]
  /\ pc' = [pc EXCEPT ![p] = IF Fixed THEN "send" ELSE "gen"] /\ UNCHANGED <<gen,q,seen,runs>>
IncGen(p) ==
  /\ pc[p] = (IF Fixed THEN "run" ELSE "gen")
  /\ gen' = [gen EXCEPT ![p] = @+1]
  /\ pc' = [pc EXCEPT ![p] = IF Fixed THEN "phase" ELSE "send"] /\ UNCHANGED <<phase,q,seen,runs>>
Send(p) ==
  /\ pc[p] = "send" /\ q' = Append(q,p) /\ pc' = [pc EXCEPT ![p] = "done"]
  /\ UNCHANGED <<phase,gen,seen,runs>>
Blocked == \E p \in P : phase[p] # "succeeded"
Fresh == seen = <<>> \/ \E p \in P : gen[p] > seen[1][p]
Main ==
  /\ q # <<>> /\ q' = Tail(q)
  /\ IF ~Blocked /\ Fresh THEN runs' = runs+1 /\ seen' = <<gen>> ELSE UNCHANGED <<runs,seen>>
  /\ UNCHANGED <<pc,phase,gen>>
Next == Main \/ \E p \in P : SetPhase(p) \/ IncGen(p) \/ Send(p)
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
AtMostOneRun == runs <= 1
EventuallyRuns == <>(runs >= 1)
====
