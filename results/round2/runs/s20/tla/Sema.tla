------------------------------ MODULE Sema ------------------------------
\* run.go:453-459: a job (restartPolicy Never) waits for a semaphore held by
\* another task; one watched-file event supersedes the waiting run.
EXTENDS Naturals
CONSTANTS FixSema
VARIABLES phase, run1, run2, poison, graphCancelled, edited
vars == <<phase, run1, run2, poison, graphCancelled, edited>>
Init == phase="waiting" /\ run1="acquire" /\ run2="none" /\ poison=0 /\ graphCancelled=FALSE /\ edited=FALSE
Edit == ~edited /\ edited'=TRUE /\ run2'="mu" /\ UNCHANGED <<phase,run1,poison,graphCancelled>> \* doCancel + new run
AcquireErr == run1="acquire" /\ edited /\ run1'="done" /\ poison'=poison+1
   /\ phase'=(IF FixSema THEN "cancelled" ELSE "failed") /\ UNCHANGED <<run2,graphCancelled,edited>>
Run2 == run2="mu" /\ run1="done" /\ run2'="acquire" /\ phase'="waiting" /\ poison'=poison+1
   /\ UNCHANGED <<run1,graphCancelled,edited>>
Pill == poison>0 /\ poison'=poison-1 /\ graphCancelled'=(graphCancelled \/ phase="failed")  \* run.go:288
   /\ UNCHANGED <<phase,run1,run2,edited>>
Next == Edit \/ AcquireErr \/ Run2 \/ Pill
Spec == Init /\ [][Next]_vars
\* no command ever ran or failed, so kit must not abort the workflow
NoSpuriousAbort == ~graphCancelled
==========================================================================
