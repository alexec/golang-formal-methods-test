------------------------------- MODULE HostStop -------------------------------
\* host.go:35-81. Leader needs 1 tick after SIGTERM to clean up. Child ignores SIGTERM and has
\* redirected its output, so Wait does not wait for it. Grace G. Fix: Cancel does not kill, Run joins stop.
EXTENDS Naturals
CONSTANTS Fix, G
VARIABLES t, ctx, term, leader, child, kitExit, stopDone
vars == <<t,ctx,term,leader,child,kitExit,stopDone>>
Init == t=0 /\ ctx=FALSE /\ term=FALSE /\ leader="up" /\ child="up" /\ kitExit=FALSE /\ stopDone=FALSE
Cancel == ~ctx /\ ctx'=TRUE /\ UNCHANGED <<t,term,leader,child,kitExit,stopDone>>
ExecKill == ~Fix /\ ctx /\ leader="up" /\ leader'="killed" /\ UNCHANGED <<t,ctx,term,child,kitExit,stopDone>>
Term == ctx /\ ~kitExit /\ ~term /\ term'=TRUE /\ UNCHANGED <<t,ctx,leader,child,kitExit,stopDone>>
Clean == term /\ t>=1 /\ leader="up" /\ leader'="clean" /\ UNCHANGED <<t,ctx,term,child,kitExit,stopDone>>
Tick == term /\ ~kitExit /\ t<G /\ (t>=1 => leader#"up") /\ t'=t+1 /\ UNCHANGED <<ctx,term,leader,child,kitExit,stopDone>>
GroupKill ==
             /\ term /\ t=G /\ ~kitExit /\ ~stopDone /\ stopDone'=TRUE /\ child'="dead"
             /\ leader'=(IF leader="up" THEN "killed" ELSE leader) /\ UNCHANGED <<t,ctx,term,kitExit>>
Exit == ctx /\ leader#"up" /\ ~kitExit /\ (Fix => stopDone) /\ kitExit'=TRUE /\ UNCHANGED <<t,ctx,term,leader,child,stopDone>>
Next == Cancel\/ExecKill\/Term\/Clean\/Tick\/GroupKill\/Exit
Spec == Init /\ [][Next]_vars
GraceHonoured == leader="killed" => t>=G
NoOrphans == kitExit => child="dead"
=============================================================================
