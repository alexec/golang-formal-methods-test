------------------------------ MODULE StaleProbe ------------------------------
\* A probe of run 1 is in flight while run 1 is cancelled and run 2 starts.
\* probe.go:21-53 checks ctx only before dialling; run.go:476-479 does not check it.
CONSTANT FixCheck
VARIABLES probe, cancelled, run2, phase, run2ready, queued
vars == <<probe,cancelled,run2,phase,run2ready,queued>>
Init == probe="check" /\ cancelled=FALSE /\ run2="none" /\ phase="starting" /\ run2ready=FALSE /\ queued=FALSE
Check == probe="check" /\ probe'=(IF cancelled THEN "end" ELSE "dial") /\ UNCHANGED <<cancelled,run2,phase,run2ready,queued>>
DialOK == probe="dial" /\ ~cancelled /\ probe'="cb" /\ UNCHANGED <<cancelled,run2,phase,run2ready,queued>>
Callback == /\ probe="cb" /\ probe'="end"
            /\ IF FixCheck /\ cancelled THEN UNCHANGED <<phase,queued>> ELSE phase'="running" /\ queued'=TRUE
            /\ UNCHANGED <<cancelled,run2,run2ready>>
Rerun == ~cancelled /\ cancelled'=TRUE /\ run2'="lock" /\ UNCHANGED <<probe,phase,run2ready,queued>>
Old == run2="lock" /\ phase'="cancelled" /\ run2'="go" /\ UNCHANGED <<probe,cancelled,run2ready,queued>>
New == run2="go" /\ phase'="starting" /\ run2'="starting" /\ UNCHANGED <<probe,cancelled,run2ready,queued>>
Next == Check \/ DialOK \/ Callback \/ Rerun \/ Old \/ New
Spec == Init /\ [][Next]_vars
RunningMeansReady == (run2="starting" /\ phase="running") => run2ready
===============================================================================
