---- MODULE Stall ----
\* Service with a port that is never ready. task_node.go:53-78,127-129; phase.go:8-17; run.go:280-313.
EXTENDS Sequences
CONSTANTS FixUnstall, FixBlocked, Policy
VARIABLES phase, word, exited
vars == <<phase,word,exited>>
\* word is the first word of Message, which is "<phase> with no output for <d> or more"
Init == phase = "starting" /\ word = "service" /\ exited = FALSE
Stall == phase \in {"starting","running"} /\ word' = phase /\ phase' = "stalled" /\ UNCHANGED exited
\* the message ends in "or more", so HasSuffix(msg,"starting") is always FALSE
Unstall == phase = "stalled" /\ phase' = (IF FixUnstall /\ word = "starting" THEN "starting" ELSE "running") /\ word' = "output" /\ UNCHANGED exited
Up == phase = "running" \/ (phase = "stalled" /\ ~(FixBlocked /\ word = "starting"))
Poison == ~exited /\ Up /\ Policy # "Always" /\ exited' = TRUE /\ UNCHANGED <<phase,word>>
Next == Stall \/ Unstall \/ Poison
Spec == Init /\ [][Next]_vars
NotRunningBeforeReady == phase # "running"
StalledStartingBlocks == phase = "stalled" => ~Up
NoExitBeforeReady == ~exited
====
