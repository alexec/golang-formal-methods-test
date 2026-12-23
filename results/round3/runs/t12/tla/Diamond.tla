---- MODULE Diamond ----
\* C depends on jobs A and B, each succeeds once. run.go:431-441,560,579; dispatch.go
EXTENDS Naturals, Sequences
CONSTANT Fixed  \* TRUE: phase=succeeded and gen++ in one step
P == {"A","B"}
VARIABLES pc, phase, gen, q, last, runs
vars == <<pc,phase,gen,q,last,runs>>
Init == /\ pc=[p \in P |-> "run"] /\ phase=[p \in P |-> "running"] /\ gen=[p \in P |-> 0]
        /\ q= <<>> /\ last=[p \in P |-> 0] /\ runs=0
Succeed(p) == /\ pc[p]="run" /\ phase'=[phase EXCEPT ![p]="succeeded"]
              /\ IF Fixed THEN pc'=[pc EXCEPT ![p]="send"] /\ gen'=[gen EXCEPT ![p]=@+1]
                 ELSE pc'=[pc EXCEPT ![p]="gen"] /\ gen'=gen
              /\ UNCHANGED <<q,last,runs>>
NextGen(p) == pc[p]="gen" /\ pc'=[pc EXCEPT ![p]="send"] /\ gen'=[gen EXCEPT ![p]=@+1] /\ UNCHANGED <<phase,q,last,runs>>
Send(p) == pc[p]="send" /\ pc'=[pc EXCEPT ![p]="end"] /\ q'=Append(q,"C") /\ UNCHANGED <<phase,gen,last,runs>>
Main == /\ q # <<>> /\ q'=Tail(q) /\ UNCHANGED <<pc,phase,gen>>
        /\ IF (\A p \in P: phase[p]="succeeded") /\ (runs=0 \/ \E p \in P: gen[p]>last[p])
           THEN last'=gen /\ runs'=runs+1 ELSE UNCHANGED <<last,runs>>
Next == Main \/ (\E p \in P: Succeed(p) \/ NextGen(p) \/ Send(p)) \/ (q= <<>> /\ (\A p \in P: pc[p]="end") /\ UNCHANGED vars)
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
OneRun == runs <= 1
Runs == <>(runs >= 1)
====
