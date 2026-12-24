---- MODULE Stall ----
\* task_node.go:44-75 ; run.go:481 (ready), 522-530 (output->unstall), 557-561 (succeeded, hook writes to same out)
EXTENDS TLC
CONSTANTS Fixed, Kind  \* Kind = "job" (with onSuccess hook) or "service" (with port)
VARIABLES phase, from, pc, queued
v == <<phase,from,pc,queued>>
Init == phase=(IF Kind="job" THEN "running" ELSE "starting") /\ from="" /\ pc="run" /\ queued=FALSE
SetS(p) == phase'=p /\ from'=(IF Fixed THEN "" ELSE from)
StallT == phase \in {"starting","running"} /\ from'=phase /\ phase'="stalled" /\ UNCHANGED <<pc,queued>>
Output == pc \in {"run","ready","hook"} /\ from#"" /\ phase'=from /\ from'="" /\ UNCHANGED <<pc,queued>>
Ready == Kind="service" /\ pc="run" /\ SetS("running") /\ pc'="ready" /\ queued'=TRUE
Exit == Kind="job" /\ pc="run" /\ SetS("succeeded") /\ pc'="hook" /\ UNCHANGED queued
HookEnd == pc="hook" /\ pc'="done" /\ queued'=TRUE /\ UNCHANGED <<phase,from>>
Next == StallT \/ Output \/ Ready \/ Exit \/ HookEnd
Spec == Init /\ [][Next]_v
SucceededSticks == pc \in {"hook","done"} => phase="succeeded"
ReadySticks == pc="ready" => phase \in {"running","stalled"}
====
