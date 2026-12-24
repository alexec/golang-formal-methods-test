---- MODULE StaleProbe ----
\* probe.go:20-58 + run.go:464-475. Each service run has a probe goroutine; it tests ctx only before the
\* request, then calls the callback unconditionally. Run 1 is superseded by run 2.
EXTENDS Naturals
CONSTANT Fixed   \* Fixed: callback ignored if ctx is done
VARIABLES cur, probe, cancelled, phase, passed
vars == <<cur, probe, cancelled, phase, passed>>
R == {1,2}
Init == cur=1 /\ probe=[r \in R |-> IF r=1 THEN "idle" ELSE "off"] /\ cancelled={} /\ phase="starting" /\ passed={}
Send(r) == probe[r]="idle" /\ probe'=[probe EXCEPT ![r]=IF r \in cancelled THEN "off" ELSE "inflight"]
           /\ UNCHANGED <<cur,cancelled,phase,passed>>
Callback(r) == /\ probe[r]="inflight" /\ probe'=[probe EXCEPT ![r]="off"] /\ passed'=passed \cup {r}
               /\ phase' = IF Fixed /\ r \in cancelled THEN phase ELSE "running"
               /\ UNCHANGED <<cur,cancelled>>
Cancel == cur=1 /\ cancelled={} /\ cancelled'={1} /\ UNCHANGED <<cur,probe,phase,passed>>
Restart == cur=1 /\ 1 \in cancelled /\ cur'=2 /\ phase'="starting" /\ probe'=[probe EXCEPT ![2]="idle"]
           /\ UNCHANGED <<cancelled,passed>>
Next == Cancel \/ Restart \/ \E r \in R: Send(r) \/ Callback(r)
Spec == Init /\ [][Next]_vars
ReadyMeansPassed == phase="running" => cur \in passed
====
