---- MODULE ContainerStop ----
\* container.go:190-195 stop goroutine of run 1 against run 2 of the same named container; restart() run.go:504-512.
CONSTANT Fixed  \* control: no stop for a container that has already exited
VARIABLES ctr, r1, r2, stopper, victim
vars == <<ctr, r1, r2, stopper, victim>>
Init == ctr = "run1" /\ r1 = "waiting" /\ r2 = "none" /\ stopper = "idle" /\ victim = "-"
Exit1 == r1 = "waiting" /\ ctr = "run1" /\ ctr' = "exited" /\ r1' = "exited" /\ UNCHANGED <<r2, stopper, victim>>
Restart == r1 = "exited" /\ r1' = "cancelled" /\ r2' = "create" /\ stopper' = (IF Fixed THEN "idle" ELSE "list") /\ UNCHANGED <<ctr, victim>>
List == stopper = "list" /\ stopper' = "stop" /\ UNCHANGED <<ctr, r1, r2, victim>>
Start2 == r2 = "create" /\ r2' = "up" /\ ctr' = "run2" /\ UNCHANGED <<r1, stopper, victim>>
StopIt == stopper = "stop" /\ stopper' = "done" /\ victim' = ctr /\ ctr' = "exited" /\ UNCHANGED <<r1, r2>>
Next == Exit1 \/ Restart \/ List \/ Start2 \/ StopIt
Spec == Init /\ [][Next]_vars
OldRunDoesNotStopNew == victim # "run2"
====
