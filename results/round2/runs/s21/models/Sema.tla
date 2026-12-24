---- MODULE Sema ----
\* One job/service T with semaphore (Seats) and Watch; run.go:368-391, 443-451, 533-549.
\* Runs 1..3; a watch event cancels the current run and queues the next.
EXTENDS Naturals
CONSTANTS FixRelease, FixAcquire, Seats, HeldByOther, Policy
R == 1..3
VARIABLES st, cancelled, free, n, phase, exited, other, logfail
vars == <<st,cancelled,free,n,phase,exited,other,logfail>>
Init ==
  /\ st = [r \in R |-> IF r = 1 THEN "lock" ELSE "none"] /\ cancelled = [r \in R |-> FALSE]
  /\ other = HeldByOther /\ free = Seats - (IF HeldByOther THEN 1 ELSE 0)
  /\ n = 1 /\ phase = "pending" /\ exited = FALSE /\ logfail = FALSE
Active(r) == st[r] \in {"acq","hold"}
Watch ==
  /\ ~exited /\ n < 3 /\ Active(n) /\ ~cancelled[n]
  /\ cancelled' = [cancelled EXCEPT ![n] = TRUE] /\ n' = n+1 /\ st' = [st EXCEPT ![n+1] = "lock"]
  /\ UNCHANGED <<free,phase,exited,other,logfail>>
Lock(r) ==
  /\ st[r] = "lock" /\ \A s \in R : ~Active(s)
  /\ st' = [st EXCEPT ![r] = "acq"] /\ phase' = "waiting" /\ UNCHANGED <<cancelled,free,n,exited,other,logfail>>
Acquire(r) ==
  /\ st[r] = "acq" /\ free > 0 /\ free' = free-1 /\ st' = [st EXCEPT ![r] = "hold"]
  /\ phase' = "running" /\ UNCHANGED <<cancelled,n,exited,other,logfail>>
AcquireErr(r) ==
  /\ st[r] = "acq" /\ cancelled[r] /\ st' = [st EXCEPT ![r] = "done"]
  /\ phase' = (IF FixAcquire THEN "cancelled" ELSE "failed")
  /\ UNCHANGED <<cancelled,free,n,exited,other,logfail>>
\* p.Run returned with a cancelled context: return without Release (535-538)
CancelExit(r) ==
  /\ st[r] = "hold" /\ cancelled[r] /\ st' = [st EXCEPT ![r] = "done"]
  /\ phase' = "cancelled" /\ free' = (IF FixRelease THEN free+1 ELSE free)
  /\ UNCHANGED <<cancelled,n,exited,other,logfail>>
NormalExit(r) ==
  /\ st[r] = "hold" /\ ~cancelled[r] /\ st' = [st EXCEPT ![r] = "done"]
  /\ phase' = "succeeded" /\ free' = free+1 /\ UNCHANGED <<cancelled,n,exited,other,logfail>>
\* os.Create(logFile) fails: return without Release (499-503)
LogErr(r) ==
  /\ st[r] = "hold" /\ st' = [st EXCEPT ![r] = "done"] /\ phase' = "failed" /\ logfail' = TRUE
  /\ free' = (IF FixRelease THEN free+1 ELSE free) /\ UNCHANGED <<cancelled,n,exited,other>>
OtherDone ==
  /\ other /\ other' = FALSE /\ free' = free+1 /\ UNCHANGED <<st,cancelled,n,phase,exited,logfail>>
\* poison pill: failed && Never => cancel the whole workflow (283-287)
Poison ==
  /\ ~exited /\ phase = "failed" /\ Policy = "Never" /\ exited' = TRUE
  /\ UNCHANGED <<st,cancelled,free,n,phase,other,logfail>>
Next == Watch \/ OtherDone \/ Poison \/ \E r \in R : Lock(r) \/ Acquire(r) \/ AcquireErr(r) \/ CancelExit(r) \/ NormalExit(r) \/ LogErr(r)
Spec == Init /\ [][Next]_vars
NoLeakOnCancel == (~logfail /\ ~other /\ \A r \in R : st[r] # "hold") => free = Seats
NoLeakOnLogErr == (n = 1 /\ ~other /\ \A r \in R : st[r] # "hold") => free = Seats
\* a file change must not end the workflow
WatchDoesNotKill == exited => logfail
====
