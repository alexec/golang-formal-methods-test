---- MODULE Restart ----
(* run.go:510-518 restart timer; policy OnFailure *)
EXTENDS Naturals, Sequences
CONSTANTS Fix
VARIABLES run, phase, timers, edits, cause
v == <<run,phase,timers,edits,cause>>
Init == run=1 /\ phase="running" /\ timers={} /\ edits=0 /\ cause="root"
Fail == run<4 /\ phase="running" /\ phase'="failed" /\ timers'=timers \cup {run} /\ UNCHANGED <<run,edits,cause>>
Succeed == phase="running" /\ phase'="succeeded" /\ UNCHANGED <<run,timers,edits,cause>>
Edit == edits=0 /\ edits'=1 /\ run'=run+1 /\ phase'="running" /\ cause'="edit" /\ UNCHANGED timers
Fire(r) == /\ r \in timers /\ timers'=timers\{r}
           /\ IF (Fix => r=run) /\ phase \in {"failed","succeeded"}
              THEN run'=run+1 /\ phase'="running" /\ cause'=("after-" \o phase)
              ELSE UNCHANGED <<run,phase,cause>>
           /\ UNCHANGED edits
Next == Fail \/ Succeed \/ Edit \/ \E r \in timers: Fire(r)
Spec == Init /\ [][Next]_v
OnFailureDoesNotRerunSuccess == cause # "after-succeeded"
====
