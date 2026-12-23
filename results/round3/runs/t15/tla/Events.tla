-------------------------------- MODULE Events --------------------------------
\* server.go:73-107. Cap=100 in the code, scaled here. N nodes; node 1 finishes at any time.
EXTENDS Naturals, Sequences
CONSTANTS Fix, N, Cap
VARIABLES phase, q, i, pc, seen, sent
vars == <<phase,q,i,pc,seen,sent>>
Init == phase="running" /\ q= <<>> /\ i=1 /\ pc="load" /\ seen="none" /\ sent=FALSE
Reg == pc#"load" \/ Fix
Load ==
        /\ pc="load" /\ i<=N /\ (Fix \/ Len(q)<Cap)
        /\ q'=Append(q, IF i=1 THEN phase ELSE "other") /\ i'=i+1 /\ UNCHANGED <<phase,pc,seen,sent>>
Store == pc="load" /\ i>N /\ pc'="read" /\ UNCHANGED <<phase,q,i,seen,sent>>
Finish == phase="running" /\ phase'="succeeded" /\ UNCHANGED <<q,i,pc,seen,sent>>
Broadcast == phase="succeeded" /\ ~sent /\ sent'=TRUE /\ q'=(IF Reg /\ (Fix\/Len(q)<Cap) THEN Append(q,phase) ELSE q) /\ UNCHANGED <<phase,i,pc,seen>>
Read == pc="read" /\ q# <<>> /\ q'=Tail(q) /\ seen'=(IF Head(q)="other" THEN seen ELSE Head(q)) /\ UNCHANGED <<phase,i,pc,sent>>
Next == Load\/Store\/Finish\/Broadcast\/Read
Spec == Init /\ [][Next]_vars /\ WF_vars(Next) /\ WF_vars(Load) /\ WF_vars(Store) /\ WF_vars(Read)
Connects == <>(pc="read")
Consistent == (pc="read" /\ sent /\ q= <<>>) => seen=phase
=============================================================================
