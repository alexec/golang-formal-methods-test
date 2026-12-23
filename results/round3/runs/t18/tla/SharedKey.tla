------------------------------ MODULE SharedKey ------------------------------
(* util/key_lock.go GetMutex and util/key_sema.go Get store in the SAME sync.Map
   under the bare key (LoadOrStore: the first caller fixes the number of seats).
   run.go:449-470: acquire mutex, then semaphore, run, release both. *)
EXTENDS Integers, FiniteSets
CONSTANTS Tasks, Mutex, Sema, Conf, Separate
VARIABLES seats, used, pc
Keys == {"k1","k2"}
Slot(kind,k) == IF Separate THEN <<kind,k>> ELSE <<"any",k>>
Slots == {"any","m","s"} \X Keys
Init == seats=[x \in Slots |-> 0] /\ used=[x \in Slots |-> 0] /\ pc=[t \in Tasks |-> "m"]
Size(x,n) == IF seats[x]=0 THEN n ELSE seats[x]
Acq(t,at,key,x,n,nxt) == /\ pc[t]=at
  /\ IF key="" THEN pc'=[pc EXCEPT ![t]=nxt] /\ UNCHANGED <<seats,used>>
     ELSE /\ seats'=[seats EXCEPT ![x]=Size(x,n)] /\ used[x] < Size(x,n)
          /\ used'=[used EXCEPT ![x]=@+1] /\ pc'=[pc EXCEPT ![t]=nxt]
Rel(t) == /\ pc[t]="run" /\ pc'=[pc EXCEPT ![t]="done"] /\ UNCHANGED seats
  /\ used'=[x \in Slots |-> used[x] - (IF Mutex[t]#"" /\ x=Slot("m",Mutex[t]) THEN 1 ELSE 0)
                                   - (IF Sema[t]#"" /\ x=Slot("s",Sema[t]) THEN 1 ELSE 0)]
Next == \/ \E t \in Tasks : \/ Acq(t,"m",Mutex[t],Slot("m",Mutex[t]),1,"s")
                            \/ Acq(t,"s",Sema[t],Slot("s",Sema[t]),Conf,"run") \/ Rel(t)
        \/ (\A t \in Tasks : pc[t]="done") /\ UNCHANGED <<seats,used,pc>>
Spec == Init /\ [][Next]_<<seats,used,pc>>
MutexHeld == \A t,u \in Tasks : t#u /\ Mutex[t]#"" /\ Mutex[t]=Mutex[u] => ~(pc[t]="run" /\ pc[u]="run")
SemaFull == \A x \in {Slot("s",k) : k \in Keys} : seats[x] \in {0,Conf}
=============================================================================
