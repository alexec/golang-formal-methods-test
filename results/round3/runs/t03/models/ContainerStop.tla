---- MODULE ContainerStop ----
(* container.go:190-195,256-283: stop looks the container up by NAME, asynchronously.
   Run 1's container has exited by itself and run 1 is in its hook (lock released); an edit
   cancels run 1's context and starts run 2, which re-uses the same container (same hash). *)
CONSTANTS Fix
VARIABLES ctx1, stop1, run2, cont
v == <<ctx1,stop1,run2,cont>>
Init == ctx1="live" /\ stop1="idle" /\ run2="no" /\ cont="exited"
Edit == ctx1="live" /\ ctx1'="done" /\ run2'="starting" /\ UNCHANGED <<stop1,cont>>
Lookup == ctx1="done" /\ stop1="idle" /\ stop1'=(IF Fix THEN "none" ELSE "found") /\ UNCHANGED <<ctx1,run2,cont>>
DockerStop == stop1="found" /\ stop1'="done" /\ cont'=(IF cont="run2" THEN "killed" ELSE cont) /\ UNCHANGED <<ctx1,run2>>
Start2 == run2="starting" /\ run2'="up" /\ cont'="run2" /\ UNCHANGED <<ctx1,stop1>>
Next == Edit \/ Lookup \/ DockerStop \/ Start2
Spec == Init /\ [][Next]_v
OldRunDoesNotKillNew == cont # "killed"
====
