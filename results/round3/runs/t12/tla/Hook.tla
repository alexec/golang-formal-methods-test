---- MODULE Hook ----
\* run.go:516-579: hook goroutine writes to `out` whose file is closed by the run goroutine's defer.
EXTENDS Naturals
CONSTANTS Fixed, Writes
VARIABLES run, file, hook, w
vars == <<run,file,hook,w>>
Init == run="succeeded" /\ file="open" /\ hook="none" /\ w=0
Spawn == run="succeeded" /\ run'="returning" /\ hook'="run" /\ UNCHANGED <<file,w>>
Close == run="returning" /\ (Fixed => hook \in {"ok","broken"}) /\ run'="end" /\ file'="closed" /\ UNCHANGED <<hook,w>>
\* funcWriter error ends exec's io.Copy; the pipe closes and the next write is SIGPIPE
HookWrite == hook="run" /\ w<Writes /\ w'=w+1 /\ hook'=(IF file="closed" THEN "broken" ELSE hook) /\ UNCHANGED <<run,file>>
HookEnd == hook="run" /\ w=Writes /\ hook'="ok" /\ UNCHANGED <<run,file,w>>
Next == Spawn \/ Close \/ HookWrite \/ HookEnd \/ UNCHANGED vars
Spec == Init /\ [][Next]_vars
HookOutputKept == hook # "broken"
====
