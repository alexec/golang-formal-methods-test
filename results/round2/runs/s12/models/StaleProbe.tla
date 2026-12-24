---- MODULE StaleProbe ----
\* probe.go:20-57 callback has no ctx check after the request; run.go:465-468. Two successive runs of a service.
CONSTANT Fixed
VARIABLES cur, cancelled, pp, phase, passed2
vars == <<cur,cancelled,pp,phase,passed2>>
Init == cur=1 /\ cancelled=FALSE /\ pp="top" /\ phase="starting" /\ passed2=FALSE
Top == pp="top" /\ pp'=(IF cancelled THEN "stop" ELSE "inflight") /\ UNCHANGED <<cur,cancelled,phase,passed2>>
Callback == pp="inflight" /\ pp'="stop" /\ phase'=(IF Fixed /\ cancelled THEN phase ELSE "running")
            /\ UNCHANGED <<cur,cancelled,passed2>>
Rerun == ~cancelled /\ cancelled'=TRUE /\ UNCHANGED <<cur,pp,phase,passed2>>
Run2 == cancelled /\ cur=1 /\ cur'=2 /\ phase'="starting" /\ UNCHANGED <<cancelled,pp,passed2>>
Probe2 == cur=2 /\ ~passed2 /\ passed2'=TRUE /\ phase'="running" /\ UNCHANGED <<cur,cancelled,pp>>
Next == Top\/Callback\/Rerun\/Run2\/Probe2
Spec == Init /\ [][Next]_vars
NewRunReady == cur=2 /\ phase="running" => passed2
====
