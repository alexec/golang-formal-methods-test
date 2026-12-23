---- MODULE StaleProbe ----
\* the probe of run 1 is between ctx check (probe.go:22) and callback (probe.go:57) when run 2 starts
CONSTANT Fixed
VARIABLES probe1, ctx1, run, phase, ready2
vars == <<probe1,ctx1,run,phase,ready2>>
Init == probe1="check" /\ ctx1=FALSE /\ run=1 /\ phase="starting" /\ ready2=FALSE
Check == probe1="check" /\ probe1'=(IF ctx1 THEN "end" ELSE "dialled") /\ UNCHANGED <<ctx1,run,phase,ready2>>
Callback == /\ probe1="dialled" /\ probe1'="end"
            /\ phase'=IF Fixed /\ ctx1 THEN phase ELSE "running"
            /\ UNCHANGED <<ctx1,run,ready2>>
Rerun == run=1 /\ ~ctx1 /\ ctx1'=TRUE /\ UNCHANGED <<probe1,run,phase,ready2>>
Start2 == ctx1 /\ run=1 /\ run'=2 /\ phase'="starting" /\ UNCHANGED <<probe1,ctx1,ready2>>
Ready2 == run=2 /\ ~ready2 /\ ready2'=TRUE /\ phase'="running" /\ UNCHANGED <<probe1,ctx1,run>>
Next == Check \/ Callback \/ Rerun \/ Start2 \/ Ready2
Spec == Init /\ [][Next]_vars
RunningIsReady == (run=2 /\ phase="running") => ready2
====
