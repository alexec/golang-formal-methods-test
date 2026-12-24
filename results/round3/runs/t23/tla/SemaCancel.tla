---- MODULE SemaCancel ----
\* Job T (policy Never) queued for a semaphore; a file event re-runs it or the user stops kit. run.go:481-487, 292-296.
EXTENDS Naturals
CONSTANTS Cause, Fixed
VARIABLES old, new, phase, pills, ctxDone, exited
vars == <<old, new, phase, pills, ctxDone, exited>>
Init == old = "acquire" /\ new = "none" /\ phase = "waiting" /\ pills = 0 /\ ctxDone = FALSE /\ exited = FALSE
Rerun == Cause = "watch" /\ new = "none" /\ new' = "queued" /\ UNCHANGED <<old, phase, pills, ctxDone, exited>>
Stop == Cause = "stop" /\ ~ctxDone /\ ctxDone' = TRUE /\ UNCHANGED <<old, new, phase, pills, exited>>
OldErr == old = "acquire" /\ (new = "queued" \/ ctxDone) /\ old' = "done"
          /\ phase' = (IF Fixed THEN "cancelled" ELSE "failed") /\ pills' = pills + 1 /\ UNCHANGED <<new, ctxDone, exited>>
NewWait == new = "queued" /\ old = "done" /\ new' = "acquire" /\ phase' = "waiting" /\ UNCHANGED <<old, pills, ctxDone, exited>>
Main == pills > 0 /\ ~ctxDone /\ pills' = pills - 1 /\ exited' = (phase = "failed") /\ ctxDone' = (phase = "failed") /\ UNCHANGED <<old, new, phase>>
Next == Rerun \/ Stop \/ OldErr \/ NewWait \/ Main
Spec == Init /\ [][Next]_vars
NoSpuriousExit == ~exited
NoFalseFailure == phase # "failed"
====
