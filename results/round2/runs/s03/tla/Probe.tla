-------------------------------- MODULE Probe --------------------------------
\* probeLoop counters, probe.go:19-56. Each step is one probe with any outcome.
EXTENDS Naturals
CONSTANTS ST, FT, MaxSteps, FixReset
VARIABLES s, f, consec, okCalls, failCalled, badFail, step
vars == <<s,f,consec,okCalls,failCalled,badFail,step>>
Init == s=0 /\ f=0 /\ consec=0 /\ okCalls=0 /\ failCalled=FALSE /\ badFail=FALSE /\ step=0
Do(ok) ==
  /\ step < MaxSteps /\ ~failCalled /\ step'=step+1
  /\ s' = IF ok THEN s+1 ELSE 0
  /\ f' = IF ok THEN (IF FixReset THEN 0 ELSE f) ELSE f+1
  /\ consec' = IF ok THEN 0 ELSE consec+1
  /\ okCalls' = IF s'=ST THEN okCalls+1 ELSE okCalls
  /\ failCalled' = (s' # ST /\ f'=FT)
  /\ badFail' = (failCalled' /\ consec' < FT)
Next == Do(TRUE) \/ Do(FALSE)
Spec == Init /\ [][Next]_vars
FailOnlyConsecutive == ~badFail          \* types/probe.go:23
ReadyOncePerRun == okCalls <= 1          \* each ready callback re-queues all children
==============================================================================
