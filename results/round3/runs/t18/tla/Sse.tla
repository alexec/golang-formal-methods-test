--------------------------------- MODULE Sse ---------------------------------
(* server.go:72-101: the handler loads all node states into its own 100-seat
   channel before the loop that reads it. Then it stores the stream. *)
EXTENDS Integers
CONSTANTS Nodes, Seats
VARIABLES n, len, pc
Init == n=0 /\ len=0 /\ pc="load"
Load == pc="load" /\ n<Nodes /\ len<Seats /\ n'=n+1 /\ len'=len+1 /\ pc'=pc
Store == pc="load" /\ n=Nodes /\ pc'="serve" /\ UNCHANGED <<n,len>>
Serve == pc="serve" /\ len'=(IF len>0 THEN len-1 ELSE 0) /\ UNCHANGED <<n,pc>>
Next == Load \/ Store \/ Serve
Spec == Init /\ [][Next]_<<n,len,pc>>
=============================================================================
