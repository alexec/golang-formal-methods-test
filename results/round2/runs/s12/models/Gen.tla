---- MODULE Gen ----
\* Child with two job parents, each run once. run.go:415-424,552-556,343-363; dispatch.go
EXTENDS Naturals, Sequences
CONSTANT Fixed
P == {"A","B"}
VARIABLES pc, ok, gen, q, seen, runs
vars == <<pc,ok,gen,q,seen,runs>>
Init == pc=[p \in P|->1] /\ ok=[p \in P|->FALSE] /\ gen=[p \in P|->0] /\ q= <<>> /\ seen= <<>> /\ runs=0
SetPhase(p) == ok'=[ok EXCEPT ![p]=TRUE] /\ UNCHANGED gen
NextGen(p) == gen'=[gen EXCEPT ![p]=1] /\ UNCHANGED ok
Step(p) == /\ pc[p]<4 /\ pc'=[pc EXCEPT ![p]=@+1] /\ UNCHANGED <<seen,runs>>
           /\ CASE pc[p]=1 -> (IF Fixed THEN NextGen(p) ELSE SetPhase(p)) /\ UNCHANGED q
                [] pc[p]=2 -> (IF Fixed THEN SetPhase(p) ELSE NextGen(p)) /\ UNCHANGED q
                [] OTHER -> q'=Append(q,p) /\ UNCHANGED <<ok,gen>>
Fresh == seen= <<>> \/ \E p \in P : gen[p]>seen[1][p]
Main == /\ q # <<>> /\ q'=Tail(q) /\ UNCHANGED <<pc,ok,gen>>
        /\ IF (\A p \in P : ok[p]) /\ Fresh THEN runs'=runs+1 /\ seen'= <<gen>> ELSE UNCHANGED <<runs,seen>>
Next == Main \/ \E p \in P : Step(p)
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
Once == runs<=1
Eventually == <>(runs>=1)
====
