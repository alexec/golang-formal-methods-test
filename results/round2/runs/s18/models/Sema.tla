---- MODULE Sema ----
\* run.go:443-556. Seats shared by independent runs, each of which may end in any way.
EXTENDS Naturals, FiniteSets
CONSTANTS Runs, Seats, FixCancel, FixLog, AllowCancel, AllowLogFail
VARIABLES pc, avail
vars == <<pc, avail>>
Init == pc=[r \in Runs |-> "wait"] /\ avail=Seats
Acquire(r) == pc[r]="wait" /\ avail>0 /\ avail'=avail-1 /\ pc'=[pc EXCEPT ![r]="held"]     \* :446
LogFail(r) == AllowLogFail /\ pc[r]="held" /\ pc'=[pc EXCEPT ![r]="logfail"]                 \* :499-503
              /\ avail' = IF FixLog THEN avail+1 ELSE avail
LogOk(r) == pc[r]="held" /\ pc'=[pc EXCEPT ![r]="exec"] /\ UNCHANGED avail
Cancel(r) == AllowCancel /\ pc[r]="exec" /\ pc'=[pc EXCEPT ![r]="cancelled"]                 \* :535-538
              /\ avail' = IF FixCancel THEN avail+1 ELSE avail
Exit(r) == pc[r]="exec" /\ \E e \in {"ok","err"}: pc'=[pc EXCEPT ![r]=e] /\ avail'=avail+1    \* :540-556
Next == \E r \in Runs: Acquire(r) \/ LogFail(r) \/ LogOk(r) \/ Cancel(r) \/ Exit(r)
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
SlotsReturned == avail + Cardinality({r \in Runs: pc[r] \in {"held","exec"}}) = Seats
NoStarvation == <>(\A r \in Runs: pc[r] # "wait")
====
