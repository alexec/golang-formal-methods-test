---- MODULE Completion ----
\* The poison pill decision, run.go:281-340, for one requested task.
CONSTANT Fixed
VARIABLES type, policy, phase, up
vars == <<type, policy, phase, up>>
Init == /\ type \in {"Job","Service"} /\ policy \in {"Always","OnFailure","Never"}
        /\ phase \in {"starting","running","stalled-starting","stalled","succeeded","skipped"}
        /\ up = (phase \in {"starting","running","stalled-starting","stalled"})
Next == UNCHANGED vars
Spec == Init /\ [][Next]_vars
Complete == phase \in {"succeeded","skipped"} \/ (phase \in {"running","stalled","stalled-starting"} /\ type = "Service")
Exits == Complete /\ policy # "Always" /\ (Fixed => ~up)
SaysRunning == Complete /\ ~Exits
NoLiveServiceKilled == Exits => ~up
StalledStartIsNotReady == phase = "stalled-starting" => ~Complete
SkippedExits == phase = "skipped" => Exits
====
