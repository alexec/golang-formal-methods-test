------------------------------ MODULE Scheduler ------------------------------
EXTENDS Naturals, TLC

CONSTANTS Cap, Jobs
ASSUME Cap = 100
ASSUME Jobs = 34

VARIABLES phase, observed, timerPending, q, sent, ui, completed

vars == <<phase, observed, timerPending, q, sent, ui, completed>>

Init == /\ phase = "running"
        /\ observed = FALSE
        /\ timerPending = FALSE
        /\ q = 0
        /\ sent = 0
        /\ ui = FALSE
        /\ completed = FALSE

TimerObserve == /\ phase = "running"
                 /\ observed' = TRUE
                 /\ timerPending' = TRUE
                 /\ UNCHANGED <<phase, q, sent, ui, completed>>

Complete == /\ phase = "running"
            /\ phase' = "succeeded"
            /\ completed' = TRUE
            /\ UNCHANGED <<observed, timerPending, q, sent, ui>>

TimerCommit == /\ timerPending
              /\ observed
              /\ phase' = "stalled"
              /\ timerPending' = FALSE
              /\ UNCHANGED <<observed, q, sent, ui, completed>>

SendStatus == /\ sent < 3 * Jobs
              /\ q < Cap
              /\ q' = q + 1
              /\ sent' = sent + 1
              /\ UNCHANGED <<phase, observed, timerPending, ui, completed>>

DrainUI == /\ ui
            /\ q > 0
            /\ q' = q - 1
            /\ UNCHANGED <<phase, observed, timerPending, sent, ui, completed>>

Next == TimerObserve \/ Complete \/ TimerCommit \/ SendStatus \/ DrainUI
Spec == Init /\ [][Next]_vars

NoOverwrite == completed => phase = "succeeded"
QueueHasCapacity == ~ui /\ sent < 3 * Jobs => q < Cap

=============================================================================
