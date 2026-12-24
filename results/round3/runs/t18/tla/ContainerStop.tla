---------------------------- MODULE ContainerStop ----------------------------
(* proc/container.go. Run i finishes by itself; restart() cancels ctx i, queues
   run i+1. The stop goroutine of run i looks the container up BY NAME and
   stops it, with no check that it belongs to run i. *)
EXTENDS Integers
CONSTANT Fixed
VARIABLES s1, r2, box
vars == <<s1,r2,box>>
Init == s1="idle" /\ r2="none" /\ box="exited"     \* run 1 already ended, ctx1 cancelled
Look == s1="idle" /\ ~Fixed /\ s1'="found" /\ UNCHANGED <<r2,box>>
Stop == s1="found" /\ s1'="done" /\ box'=(IF box="up2" THEN "stopped-by-run1" ELSE box) /\ UNCHANGED r2
R2 == \/ r2="none" /\ r2'="listed" /\ UNCHANGED <<s1,box>>
      \/ r2="listed" /\ r2'="created" /\ UNCHANGED <<s1,box>> \* 409 conflict ignored, same id reused
      \/ r2="created" /\ r2'="up" /\ box'="up2" /\ UNCHANGED s1
Next == Look \/ Stop \/ R2
Spec == Init /\ [][Next]_vars
NewRunSafe == box # "stopped-by-run1"
=============================================================================
