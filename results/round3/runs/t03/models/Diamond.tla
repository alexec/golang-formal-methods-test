---- MODULE Diamond ----
(* run.go:564 status "succeeded", 572 hook, 584 queueChildren (nextGen + childEvent);
   dispatch run.go:353-378 + dispatch.go fresh/record. Each parent succeeds once. *)
EXTENDS Naturals, Sequences
CONSTANTS Fix
P == {"p","q"}
VARIABLES phase, gen, pc, q, seen, starts
v == <<phase,gen,pc,q,seen,starts>>
Init == /\ phase=[x \in P|->"running"] /\ gen=[x \in P|->0] /\ pc=[x \in P|->"proc"]
        /\ q= <<>> /\ seen=[x \in P|->0] /\ starts=0
Succeed(x) == /\ pc[x]="proc" /\ pc'=[pc EXCEPT ![x]="hook"] /\ phase'=[phase EXCEPT ![x]="succeeded"]
              /\ gen'=IF Fix THEN [gen EXCEPT ![x]=@+1] ELSE gen   \* fix: phase+gen in one step
              /\ UNCHANGED <<q,seen,starts>>
NextGen(x) == /\ pc[x]="hook" /\ pc'=[pc EXCEPT ![x]="queue"]
              /\ gen'=IF Fix THEN gen ELSE [gen EXCEPT ![x]=@+1]
              /\ UNCHANGED <<phase,q,seen,starts>>
Queue(x) == pc[x]="queue" /\ pc'=[pc EXCEPT ![x]="end"] /\ q'=Append(q,x) /\ UNCHANGED <<phase,gen,seen,starts>>
Main == /\ q# <<>> /\ q'=Tail(q)
        /\ IF (\A x \in P: phase[x]="succeeded") /\ (starts=0 \/ \E x \in P: gen[x]>seen[x])
           THEN seen'=gen /\ starts'=starts+1 ELSE UNCHANGED <<seen,starts>>
        /\ UNCHANGED <<phase,gen,pc>>
Next == Main \/ \E x \in P: Succeed(x) \/ NextGen(x) \/ Queue(x)
Spec == Init /\ [][Next]_v
ChildRunsOnce == starts <= 1
====
