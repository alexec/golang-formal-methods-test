------------------------------- MODULE Outcome -------------------------------
\* One task run and how its end is treated (run.go:292-299,464-469,477-496,520-524,554-575).
\* Cause: "probe" liveness/readiness failure; "log" os.Create fails; "exit" process exits 1.
EXTENDS Naturals
CONSTANTS Fix, Cause, Policy
VARIABLES pc, phase, ctx, poison, exited, restarted, hook
vars == <<pc,phase,ctx,poison,exited,restarted,hook>>
Init == pc="proc" /\ phase="running" /\ ctx=FALSE /\ poison=FALSE /\ exited=FALSE /\ restarted=FALSE /\ hook=FALSE
Fail ==
        /\ pc="proc" /\ phase'="failed" /\ poison'=TRUE
        /\ IF Cause="probe" THEN pc'="cancel" ELSE
           IF Cause="log" /\ ~Fix THEN pc'="ret" ELSE pc'="hook"
        /\ UNCHANGED <<ctx,exited,restarted,hook>>
ProbeCancel == pc="cancel" /\ ctx'=TRUE /\ pc'="wait" /\ UNCHANGED <<phase,poison,exited,restarted,hook>>
RunReturns ==
        /\ pc="wait"
        /\ IF Fix THEN pc'="hook" /\ UNCHANGED <<phase,poison>>
           ELSE pc'="ret" /\ phase'="cancelled" /\ poison'=TRUE
        /\ UNCHANGED <<ctx,exited,restarted,hook>>
Hook ==
        /\ pc="hook" /\ hook'=TRUE /\ pc'=(IF Policy="Never" THEN "ret" ELSE "restart")
        /\ UNCHANGED <<phase,ctx,poison,exited,restarted>>
Restart == pc="restart" /\ restarted'=TRUE /\ pc'="ret" /\ UNCHANGED <<phase,ctx,poison,exited,hook>>
Main ==
        /\ poison /\ poison'=FALSE /\ exited'=(exited \/ (phase="failed" /\ Policy="Never"))
        /\ UNCHANGED <<pc,phase,ctx,restarted,hook>>
Next == Fail\/ProbeCancel\/RunReturns\/Hook\/Restart\/Main
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
Handled == <>(exited \/ restarted)
HookRuns == <>hook
=============================================================================
