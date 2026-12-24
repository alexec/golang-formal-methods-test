------------------------------ MODULE StaleProbe ------------------------------
\* An HTTP probe of run 1 is in flight when run 1 is replaced (probe.go:20-58, run.go:385-433,486-489).
EXTENDS Naturals
CONSTANT Fix
VARIABLES ctx1, probe, run, phase, ready2
vars == <<ctx1,probe,run,phase,ready2>>
Init == ctx1=FALSE /\ probe="idle" /\ run=1 /\ phase="starting" /\ ready2=FALSE
Send == probe="idle" /\ ~ctx1 /\ probe'="inflight" /\ UNCHANGED <<ctx1,run,phase,ready2>>
Resp == probe="inflight" /\ probe'="ok" /\ UNCHANGED <<ctx1,run,phase,ready2>>
Callback ==
            /\ probe="ok" /\ probe'="done" /\ phase'=(IF Fix /\ ctx1 THEN phase ELSE "running")
            /\ UNCHANGED <<ctx1,run,ready2>>
Cancel1 == run=1 /\ ~ctx1 /\ ctx1'=TRUE /\ phase'="cancelled" /\ UNCHANGED <<probe,run,ready2>>
Start2 == ctx1 /\ run=1 /\ run'=2 /\ phase'="starting" /\ UNCHANGED <<ctx1,probe,ready2>>
Ready2 == run=2 /\ ~ready2 /\ ready2'=TRUE /\ phase'="running" /\ UNCHANGED <<ctx1,probe,run>>
Next == Send\/Resp\/Callback\/Cancel1\/Start2\/Ready2
Spec == Init /\ [][Next]_vars
RunningMeansReady == (run=2 /\ phase="running") => ready2
=============================================================================
