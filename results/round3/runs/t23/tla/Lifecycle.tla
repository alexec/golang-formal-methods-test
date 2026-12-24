---- MODULE Lifecycle ----
\* One service, effective policy Always. run.go:456-576 + probe.go:14-60.
\* ProbeIn: the pc values in which the (unsynchronised) probe may cross its failure threshold.
\* FailIsRestart: control; a probe failure is handled like a crash instead of like a user cancel.
EXTENDS Naturals
CONSTANTS ProbeIn, FailIsRestart
VARIABLES pc, run, cancelled, phase
vars == <<pc, run, cancelled, phase>>
Init == pc = "sema" /\ run = 1 /\ cancelled = FALSE /\ phase = "waiting"
Acquire == pc = "sema" /\ ~cancelled /\ pc' = "proc" /\ phase' = "starting" /\ UNCHANGED <<run, cancelled>>
SemaCancelled == pc = "sema" /\ cancelled /\ pc' = "done" /\ phase' = "failed" /\ UNCHANGED <<run, cancelled>>
\* run.go:459-463, 473-474: status failed, then cancel()
ProbeFail == /\ pc \in ProbeIn /\ ~cancelled /\ phase' = "failed"
             /\ IF FailIsRestart THEN pc' = "restart" /\ UNCHANGED cancelled
                                 ELSE cancelled' = TRUE /\ UNCHANGED pc
             /\ UNCHANGED run
Crash == pc = "proc" /\ ~cancelled /\ pc' = "restart" /\ phase' = "failed" /\ UNCHANGED <<run, cancelled>>
\* run.go:550-553
ExitCancelled == pc = "proc" /\ cancelled /\ pc' = "done" /\ phase' = "cancelled" /\ UNCHANGED <<run, cancelled>>
\* run.go:504-512
RestartFire == pc = "restart" /\ ~cancelled /\ run < 3 /\ run' = run + 1 /\ pc' = "sema" /\ phase' = "waiting" /\ UNCHANGED cancelled
RestartAbort == pc = "restart" /\ cancelled /\ pc' = "done" /\ UNCHANGED <<run, cancelled, phase>>
Next == Acquire \/ SemaCancelled \/ ProbeFail \/ Crash \/ ExitCancelled \/ RestartFire \/ RestartAbort
Spec == Init /\ [][Next]_vars
\* nobody (user, newer run) cancelled the service, so it must never end for good
NeverDead == pc # "done"
\* a task that is still queued for its semaphore has not started, so a probe cannot fail it
QueuedNotFailed == pc = "sema" => phase = "waiting"
====
