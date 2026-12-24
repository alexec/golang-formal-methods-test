---- MODULE Probe ----
\* Service, restartPolicy Always. run.go:455-475, 489-497, 533-551; probe.go:20-59.
EXTENDS Naturals
CONSTANTS FixLive,   \* run.go:535 distinguishes a probe failure from an external cancel
          FixWindow, \* a probe cannot cancel/alter a run whose process has already exited
          FT, ProcCanDie, MaxRuns
VARIABLES proc, phase, ctx, pc, inflight, succ, fail, runs, why, gen
vars == <<proc,phase,ctx,pc,inflight,succ,fail,runs,why,gen>>
Init ==
  /\ proc = "up" /\ phase = "starting" /\ ctx = "live" /\ pc = "run" /\ inflight = "none"
  /\ succ = 0 /\ fail = 0 /\ runs = 1 /\ why = "none" /\ gen = 0
Sat(x) == IF x > FT + 1 THEN FT + 1 ELSE x
ProbeOn == ~(FixWindow /\ pc # "run")
\* the loop checks ctx, then dials; the result arrives later
Dial ==
  /\ inflight = "none" /\ ctx = "live" /\ pc # "end" /\ ProbeOn
  /\ inflight' \in (IF proc = "up" THEN {"ok","bad"} ELSE {"bad"})
  /\ UNCHANGED <<proc,phase,ctx,pc,succ,fail,runs,why,gen>>
Result ==
  /\ inflight # "none" /\ inflight' = "none"
  /\ IF ~ProbeOn THEN UNCHANGED <<phase,ctx,succ,fail,why,gen>>
     ELSE IF inflight = "ok"
     THEN /\ succ' = Sat(succ+1) /\ fail' = 0
          /\ IF succ' = 1 THEN phase' = "running" /\ gen' = (IF gen < 3 THEN gen+1 ELSE gen) ELSE UNCHANGED <<phase,gen>>
          /\ UNCHANGED <<ctx,why>>
     ELSE /\ fail' = Sat(fail+1) /\ succ' = 0 /\ UNCHANGED gen
          /\ IF fail' = FT THEN phase' = "failed" /\ ctx' = "cancelled" /\ why' = "probe" ELSE UNCHANGED <<phase,ctx,why>>
  /\ UNCHANGED <<proc,pc,runs>>
Die == ProcCanDie /\ pc = "run" /\ proc = "up" /\ proc' = "down" /\ UNCHANGED <<phase,ctx,pc,inflight,succ,fail,runs,why,gen>>
Kill == ctx = "cancelled" /\ proc = "up" /\ proc' = "down" /\ UNCHANGED <<phase,ctx,pc,inflight,succ,fail,runs,why,gen>>
RunReturns ==
  /\ pc = "run" /\ proc = "down"
  /\ IF ctx = "cancelled" /\ ~FixLive THEN phase' = "cancelled" /\ pc' = "end"
     ELSE phase' = "failed" /\ pc' = "restart"
  /\ UNCHANGED <<proc,ctx,inflight,succ,fail,runs,why,gen>>
\* restart(): select on ctx.Done / 3 s timer
RestartAborted ==
  /\ pc = "restart" /\ ctx = "cancelled" /\ ~FixLive /\ pc' = "end"
  /\ UNCHANGED <<proc,phase,ctx,inflight,succ,fail,runs,why,gen>>
RestartFires ==
  /\ pc = "restart" /\ (ctx = "live" \/ FixLive) /\ runs < MaxRuns
  /\ runs' = runs+1 /\ proc' = "up" /\ phase' = "starting" /\ ctx' = "live" /\ pc' = "run"
  /\ inflight' = "none" /\ succ' = 0 /\ fail' = 0 /\ why' = "none" /\ UNCHANGED gen
Next == Dial \/ Result \/ Die \/ Kill \/ RunReturns \/ RestartAborted \/ RestartFires
Spec == Init /\ [][Next]_vars
\* no watch event and no shutdown is modelled, so a service with Always must never end
NeverGivesUp == pc # "end"
NoDeadEndAfterCrash == ~(pc = "end" /\ phase = "failed")
DeadIsNotRunning == ~(pc = "restart" /\ phase = "running")
ChildrenReleasedOncePerRun == gen <= runs
====
