-------------------------------- MODULE Stall --------------------------------
\* run.go:213-222,530; task_node.go:53-63; phase.go. T is the stalled timeout.
\* A silent service starts at a free time s. B (its sibling) may end at any time; C needs both.
EXTENDS Naturals
CONSTANTS Fix, T, Max
VARIABLES now, s, phase, deadline, ready, bdone, c
vars == <<now,s,phase,deadline,ready,bdone,c>>
Init == now=0 /\ s=0 /\ phase="pending" /\ deadline=T /\ ready=FALSE /\ bdone=FALSE /\ c=FALSE
Start ==
         /\ phase="pending" /\ now<Max-T /\ phase'="starting" /\ s'=now
         /\ deadline'=(IF Fix THEN now+T ELSE deadline) /\ UNCHANGED <<now,ready,bdone,c>>
Fire ==
        /\ deadline=now /\ deadline'=Max+99
        /\ phase'=(IF phase\in{"starting","running"} THEN "stalled" ELSE phase)
        /\ UNCHANGED <<now,s,ready,bdone,c>>
Ready == phase\in{"starting","stalled"} /\ ~ready /\ ready'=TRUE /\ phase'="running" /\ UNCHANGED <<now,s,deadline,bdone,c>>
BDone ==
         /\ ~bdone /\ bdone'=TRUE
         /\ c'=(IF Fix THEN phase\in{"running","stalled"} /\ ready ELSE phase\in{"running","stalled"})
         /\ UNCHANGED <<now,s,phase,deadline,ready>>
Tick == now<Max /\ deadline#now /\ now'=now+1 /\ UNCHANGED <<s,phase,deadline,ready,bdone,c>>
Next == Start\/Fire\/Ready\/BDone\/Tick
Spec == Init /\ [][Next]_vars
NotEarly == phase="stalled" => now-s>=T
NotMissed == (phase="starting" /\ now>s+T) => FALSE
ChildAfterReady == c => ready
=============================================================================
