---- MODULE Dispatch ----
\* run.go:341-368, 404-424, 552-556 and dispatch.go. Jobs A,B each succeed once; child C depends on both.
EXTENDS Naturals, Sequences
CONSTANT Fixed      \* Fixed: gen is bumped before the phase becomes "succeeded"
P == {"A","B"}
VARIABLES pc, phase, gen, q, seen, runs
vars == <<pc, phase, gen, q, seen, runs>>
Init == pc=[p \in P |-> 0] /\ phase=[p \in P |-> "running"] /\ gen=[p \in P |-> 0] /\ q= <<>>
        /\ seen=[p \in P |-> 0] /\ runs=0
Status(p) == phase'=[phase EXCEPT ![p]="succeeded"] /\ UNCHANGED gen
Gen(p) == gen'=[gen EXCEPT ![p]=@+1] /\ UNCHANGED phase
S1(p) == pc[p]=0 /\ pc'=[pc EXCEPT ![p]=1] /\ (IF Fixed THEN Gen(p) ELSE Status(p)) /\ UNCHANGED <<q,seen,runs>>
S2(p) == pc[p]=1 /\ pc'=[pc EXCEPT ![p]=2] /\ (IF Fixed THEN Status(p) ELSE Gen(p)) /\ UNCHANGED <<q,seen,runs>>
S3(p) == pc[p]=2 /\ pc'=[pc EXCEPT ![p]=3] /\ q'=Append(q,p) /\ UNCHANGED <<phase,gen,seen,runs>>
Main == /\ q # <<>> /\ q'=Tail(q) /\ UNCHANGED <<pc,phase,gen>>
        /\ IF (\A p \in P: phase[p]="succeeded") /\ (runs=0 \/ \E p \in P: gen[p]>seen[p])
           THEN runs'=runs+1 /\ seen'=gen ELSE UNCHANGED <<runs,seen>>
Next == Main \/ \E p \in P: S1(p) \/ S2(p) \/ S3(p)
Spec == Init /\ [][Next]_vars
RunsOnce == runs <= 1
Reached == (\A p \in P: pc[p]=3) /\ q = <<>> => runs>=1
====
