---- MODULE Scheduler ----
EXTENDS Naturals, TLC

CONSTANTS Pending, Running, Succeeded, Stalled, Cancelled
CONSTANTS Job, Service

VARIABLES phase, runCount, completed, uiEnabled, hookRunning, shutdown

vars == <<phase, runCount, completed, uiEnabled, hookRunning, shutdown>>

Init == /\ phase = Pending
        /\ runCount = 0
        /\ completed = FALSE
        /\ uiEnabled = FALSE
        /\ hookRunning = FALSE
        /\ shutdown = FALSE

Start == /\ phase = Pending
         /\ phase' = Running
         /\ runCount' = runCount + 1
         /\ UNCHANGED <<completed, uiEnabled, hookRunning, shutdown>>

Finish == /\ phase = Running
          /\ phase' = Succeeded
          /\ completed' = TRUE
          /\ UNCHANGED <<runCount, uiEnabled, hookRunning, shutdown>>

Stall == /\ phase = Running
         /\ phase' = Stalled
         /\ UNCHANGED <<runCount, completed, uiEnabled, hookRunning, shutdown>>

TimerAfterFinish == /\ phase = Succeeded
                    /\ phase' = Stalled
                    /\ UNCHANGED <<runCount, completed, uiEnabled, hookRunning, shutdown>>

Cancel == /\ shutdown = FALSE
          /\ shutdown' = TRUE
          /\ UNCHANGED <<phase, runCount, completed, uiEnabled, hookRunning>>

HookStart == /\ shutdown = TRUE
             /\ hookRunning = FALSE
             /\ hookRunning' = TRUE
             /\ UNCHANGED <<phase, runCount, completed, uiEnabled, shutdown>>

HookFinish == /\ hookRunning = TRUE
              /\ hookRunning' = FALSE
              /\ UNCHANGED <<phase, runCount, completed, uiEnabled, shutdown>>

Next == Start \/ Finish \/ Stall \/ TimerAfterFinish \/ Cancel \/ HookStart \/ HookFinish

AtMostOneSuccess == runCount <= 1
FinalStatusStable == completed => phase = Succeeded
Spec == Init /\ [][Next]_vars
THEOREM Spec => []AtMostOneSuccess
THEOREM Spec => []FinalStatusStable

====
