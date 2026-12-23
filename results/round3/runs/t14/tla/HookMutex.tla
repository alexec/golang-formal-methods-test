---- MODULE HookMutex ----
\* run.go:447-453 (deferred unlock) , 561, 601-605 (hook locks again)
CONSTANTS Fixed, HookKey
VARIABLES pc, held
v == <<pc,held>>
Init == pc="lock" /\ held={}
Lock == pc="lock" /\ "M" \notin held /\ held'=held \cup {"M"} /\ pc'="run"
Run == pc="run" /\ pc'="hook" /\ held'=(IF Fixed THEN held \ {"M"} ELSE held)
HookLock == pc="hook" /\ HookKey \notin held /\ held'=held \cup {HookKey} /\ pc'="hookrun"
HookRun == pc="hookrun" /\ held'=held \ {HookKey} /\ pc'="unlock"
Unlock == pc="unlock" /\ held'=held \ {"M"} /\ pc'="done"
Next == Lock \/ Run \/ HookLock \/ HookRun \/ Unlock \/ (pc="done" /\ UNCHANGED v)
Spec == Init /\ [][Next]_v
====
