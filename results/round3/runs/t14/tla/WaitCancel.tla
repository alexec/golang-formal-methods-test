---- MODULE WaitCancel ----
\* run.go:377-402, 447-465, 290-294. Lock = "sema" or "mutex"; task is a portless service in the mutex case, job (Never) for sema
CONSTANTS Fixed, Lock
VARIABLES old, new, phase, cancelled, kitDead, childQueued, holder
v == <<old,new,phase,cancelled,kitDead,childQueued,holder>>
Init == old="wait" /\ new="none" /\ phase="waiting" /\ cancelled=FALSE /\ kitDead=FALSE /\ childQueued=FALSE /\ holder=TRUE
U == UNCHANGED kitDead
WatchEv == ~cancelled /\ old="wait" /\ cancelled'=TRUE /\ new'="queued" /\ UNCHANGED <<old,phase,childQueued,holder>> /\ U
SemaErr == Lock="sema" /\ old="wait" /\ cancelled /\ old'="done" /\ phase'=(IF Fixed THEN "cancelled" ELSE "failed") /\ UNCHANGED <<new,cancelled,childQueued,holder>> /\ U
Release == holder /\ holder'=FALSE /\ UNCHANGED <<old,new,phase,cancelled,childQueued>> /\ U
Got == Lock="mutex" /\ old="wait" /\ ~holder /\ IF Fixed /\ cancelled THEN old'="done" /\ UNCHANGED <<new,phase,cancelled,childQueued,holder>> /\ U
   ELSE old'=(IF cancelled THEN "startfail" ELSE "up") /\ phase'="running" /\ childQueued'=TRUE /\ UNCHANGED <<new,cancelled,holder>> /\ U
StartFail == old="startfail" /\ old'="done" /\ phase'="cancelled" /\ UNCHANGED <<new,cancelled,childQueued,holder>> /\ U
NewRun == new="queued" /\ old="done" /\ new'="wait" /\ phase'="waiting" /\ UNCHANGED <<old,cancelled,childQueued,holder>> /\ U
Pill == Lock="sema" /\ phase="failed" /\ kitDead'=TRUE /\ UNCHANGED <<old,new,phase,cancelled,childQueued,holder>>
Next == WatchEv \/ SemaErr \/ Release \/ Got \/ StartFail \/ NewRun \/ Pill
Spec == Init /\ [][Next]_v
RerunDoesNotKillKit == ~kitDead
ChildrenOnlyIfStarted == childQueued => old="up"
====
