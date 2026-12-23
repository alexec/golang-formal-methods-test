---- MODULE Sema ----
\* a job (restartPolicy Never) waits at sema.Acquire, run.go:460-469, 293-300, 379-409
EXTENDS Naturals
CONSTANT Fixed
VARIABLES pc, phase, ctx, poison, kit, user, rerun
vars == <<pc,phase,ctx,poison,kit,user,rerun>>
Init == pc="acquire" /\ phase="waiting" /\ ctx=FALSE /\ poison=0 /\ kit=FALSE /\ user=FALSE /\ rerun=FALSE
FileChange == ~kit /\ ~rerun /\ pc="acquire" /\ rerun'=TRUE /\ ctx'=TRUE /\ UNCHANGED <<pc,phase,poison,kit,user>>
CtrlC == ~kit /\ user'=TRUE /\ kit'=TRUE /\ ctx'=TRUE /\ UNCHANGED <<pc,phase,poison,rerun>>
AcqErr == pc="acquire" /\ ctx /\ pc'="done" /\ poison'=poison+1 /\ phase'=(IF Fixed THEN "cancelled" ELSE "failed")
          /\ UNCHANGED <<ctx,kit,user,rerun>>
Run2 == pc="done" /\ rerun /\ ~kit /\ pc'="acquire" /\ rerun'=FALSE /\ ctx'=FALSE /\ phase'="waiting" /\ UNCHANGED <<poison,kit,user>>
Main == poison>0 /\ ~kit /\ poison'=poison-1 /\ (IF phase="failed" THEN kit'=TRUE /\ ctx'=TRUE ELSE UNCHANGED <<kit,ctx>>)
        /\ UNCHANGED <<pc,phase,user,rerun>>
Next == FileChange \/ CtrlC \/ AcqErr \/ Run2 \/ Main
Spec == Init /\ [][Next]_vars
Bound == poison<3
OnlyUserStops == kit => user
CleanInterrupt == (user /\ pc="done") => phase#"failed"
====
