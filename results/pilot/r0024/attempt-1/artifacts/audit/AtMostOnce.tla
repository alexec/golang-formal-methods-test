---------------------------- MODULE AtMostOnce ----------------------------
EXTENDS Naturals
VARIABLES ready, done, queue, successes
vars == <<ready, done, queue, successes>>
Init == /\ ready = FALSE /\ done = FALSE /\ queue = 0 /\ successes = 0
ReadinessSuccess == /\ ~ready /\ ready' = TRUE /\ queue' = queue + 1
                   /\ UNCHANGED <<done, successes>>
ServiceComplete == /\ ready /\ ~done /\ done' = TRUE /\ queue' = queue + 1
                   /\ UNCHANGED <<ready, successes>>
RunQueuedJob == /\ queue > 0 /\ queue' = queue - 1
               /\ successes' = successes + 1
               /\ UNCHANGED <<ready, done>>
Next == ReadinessSuccess \/ ServiceComplete \/ RunQueuedJob
Spec == Init /\ [][Next]_vars
AtMostOnce == successes <= 1
=============================================================================
