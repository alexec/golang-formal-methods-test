---- MODULE LivenessNever ----
\* Requested service, restartPolicy Never, liveness probe fails. run.go:281-340, 460-463, 550-553, 249-276.
EXTENDS Naturals
CONSTANT KeepFailed   \* control: run.go:551 does not overwrite "failed"
VARIABLES phase, pc, pills, graphCancelled
vars == <<phase, pc, pills, graphCancelled>>
Init == phase = "running" /\ pc = "proc" /\ pills = 0 /\ graphCancelled = FALSE
ProbeFail == pc = "proc" /\ phase = "running" /\ ~graphCancelled /\ phase' = "failed" /\ pills' = pills + 1 /\ pc' = "killed" /\ UNCHANGED graphCancelled
Exit == pc = "killed" /\ pc' = "done" /\ phase' = (IF KeepFailed THEN phase ELSE "cancelled") /\ pills' = pills + 2 /\ UNCHANGED graphCancelled
Main == pills > 0 /\ ~graphCancelled /\ pills' = pills - 1 /\ graphCancelled' = (phase = "failed") /\ UNCHANGED <<phase, pc>>
Next == ProbeFail \/ Exit \/ Main
Spec == Init /\ [][Next]_vars
\* wg done and ctx done => RunSubgraph returns; it must report the failure
ReportsFailure == (pc = "done" /\ graphCancelled) => phase = "failed"
\* task dead, no event left, ctx not cancelled => kit hangs with nothing running
NoHang == ~(pc = "done" /\ pills = 0 /\ ~graphCancelled)
====
