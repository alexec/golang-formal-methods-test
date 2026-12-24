---- MODULE StaleProbe ----
\* probe.go:21-56 checks ctx, then dials, then calls back. The callback of run 1 writes the node status of run 2.
CONSTANT Fixed  \* control: check ctx again before the callback
VARIABLES probe, run, c1, phase, proc2
vars == <<probe, run, c1, phase, proc2>>
Init == probe = "check" /\ run = 1 /\ c1 = FALSE /\ phase = "starting" /\ proc2 = FALSE
Check == probe = "check" /\ probe' = (IF c1 THEN "end" ELSE "dial") /\ UNCHANGED <<run, c1, phase, proc2>>
Dial == probe = "dial" /\ probe' = "cb" /\ UNCHANGED <<run, c1, phase, proc2>>
Callback == probe = "cb" /\ probe' = "end" /\ phase' = (IF Fixed /\ c1 THEN phase ELSE "running") /\ UNCHANGED <<run, c1, proc2>>
Cancel1 == ~c1 /\ c1' = TRUE /\ UNCHANGED <<probe, run, phase, proc2>>
Run2 == c1 /\ run = 1 /\ run' = 2 /\ phase' = "waiting" /\ UNCHANGED <<probe, c1, proc2>>
Next == Check \/ Dial \/ Callback \/ Cancel1 \/ Run2
Spec == Init /\ [][Next]_vars
RunningIsReal == (run = 2 /\ phase = "running") => proc2
====
