---- MODULE ContStop ----
\* proc/container.go:190-195,256-283: run 1 stops "the container with my name"; run.go:510-513
CONSTANT Fixed
VARIABLES ctx1, stop1, box
Init == ctx1=FALSE /\ stop1="wait" /\ box="exited"
Restart == ~ctx1 /\ ctx1'=TRUE /\ UNCHANGED <<stop1,box>>
Stop1 == ctx1 /\ stop1="wait" /\ stop1'="done" /\ box'=(IF box="run2" THEN "run2killed" ELSE box) /\ UNCHANGED ctx1
Start2 == ctx1 /\ box="exited" /\ (Fixed => stop1="done") /\ box'="run2" /\ UNCHANGED <<ctx1,stop1>>
Next == Restart \/ Stop1 \/ Start2
Spec == Init /\ [][Next]_<<ctx1,stop1,box>>
Run2Safe == box#"run2killed"
====
