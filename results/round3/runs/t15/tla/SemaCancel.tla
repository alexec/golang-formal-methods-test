------------------------------ MODULE SemaCancel ------------------------------
\* Jobs A and B share a one-seat semaphore; the user interrupts (run.go:252-277,463-472,556-559).
CONSTANT Fix
T == {"A","B"}
VARIABLES phase, seat, ctx
vars == <<phase,seat,ctx>>
Init == phase=[t \in T|->"waiting"] /\ seat="free" /\ ctx=FALSE
Acquire(t) == ~ctx /\ phase[t]="waiting" /\ seat="free" /\ seat'=t /\ phase'=[phase EXCEPT ![t]="running"] /\ UNCHANGED ctx
Interrupt == ~ctx /\ ctx'=TRUE /\ UNCHANGED <<phase,seat>>
AcquireErr(t) == ctx /\ phase[t]="waiting" /\ phase'=[phase EXCEPT ![t]=IF Fix THEN "cancelled" ELSE "failed"] /\ UNCHANGED <<seat,ctx>>
Stop(t) == ctx /\ phase[t]="running" /\ phase'=[phase EXCEPT ![t]="cancelled"] /\ seat'="free" /\ UNCHANGED ctx
Next == Interrupt \/ \E t \in T: Acquire(t)\/AcquireErr(t)\/Stop(t)
Spec == Init /\ [][Next]_vars
NoFalseFailure == \A t \in T: phase[t] # "failed"
=============================================================================
