---- MODULE WatcherErr ----
(* fsnotify backend_inotify.go sendError blocks on the unbuffered Errors channel; run.go:155-183
   receives only from Events *)
EXTENDS Naturals
CONSTANTS Fix
VARIABLES reader, edits, seen
v == <<reader,edits,seen>>
Init == reader="read" /\ edits=0 /\ seen=0
Edit == edits<2 /\ edits'=edits+1 /\ UNCHANGED <<reader,seen>>
Overflow == reader="read" /\ reader'="sendError" /\ UNCHANGED <<edits,seen>>
Recv == reader="read" /\ seen<edits /\ seen'=edits /\ UNCHANGED <<reader,edits>>
RecvErr == Fix /\ reader="sendError" /\ reader'="read" /\ UNCHANGED <<edits,seen>>
Next == Edit \/ Overflow \/ Recv \/ RecvErr
Spec == Init /\ [][Next]_v /\ SF_v(Recv) /\ WF_v(RecvErr)
EditsSeen == <>[](seen=edits)
====
