---- MODULE ProbeRun ----
\* one run of a service, run.go:285-300,473-515,551-576; probe.go:21-63
EXTENDS Naturals
CONSTANTS Fixed, Policy, Cause   \* Cause: "hung" process stays up; "crash" process exits by itself
VARIABLES pc, proc, phase, ctx, healthy, poison, kit, probeFailed
vars == <<pc,proc,phase,ctx,healthy,poison,kit,probeFailed>>
Init == pc="run" /\ proc="up" /\ phase="starting" /\ ctx=FALSE /\ healthy=FALSE /\ poison=0 /\ kit=FALSE /\ probeFailed=FALSE
ProbeOK == /\ ~ctx /\ ~healthy /\ proc="up" /\ healthy'=TRUE /\ phase'="running" /\ poison'=poison+1
           /\ UNCHANGED <<pc,proc,ctx,kit,probeFailed>>
\* threshold reached: status failed, poison, cancel() (run.go:474-490)
ProbeBad == /\ ~ctx /\ healthy /\ (Cause="hung" \/ proc="dead") /\ (Fixed => pc="run")
            /\ healthy'=FALSE /\ phase'="failed" /\ poison'=poison+1 /\ ctx'=TRUE /\ probeFailed'=TRUE
            /\ UNCHANGED <<pc,proc,kit>>
Crash == Cause="crash" /\ healthy /\ proc="up" /\ pc="run" /\ proc'="dead" /\ UNCHANGED <<pc,phase,ctx,healthy,poison,kit,probeFailed>>
\* p.Run returns
RunRet == /\ pc="run" /\ (proc="dead" \/ ctx) /\ proc'="dead" /\ poison'=poison+1
          /\ IF ctx /\ ~(Fixed /\ probeFailed)
             THEN phase'="cancelled" /\ pc'="done"
             ELSE phase'="failed" /\ pc'=IF Policy="Never" THEN "done" ELSE "restart"
          /\ UNCHANGED <<ctx,healthy,kit,probeFailed>>
Restart == /\ pc="restart" /\ pc'= IF (IF Fixed THEN kit ELSE ctx) THEN "done" ELSE "restarted"
           /\ UNCHANGED <<proc,phase,ctx,healthy,poison,kit,probeFailed>>
Main == /\ poison>0 /\ ~kit /\ poison'=poison-1
        /\ IF phase="failed" /\ Policy="Never" THEN kit'=TRUE /\ ctx'=TRUE ELSE UNCHANGED <<kit,ctx>>
        /\ UNCHANGED <<pc,proc,phase,healthy,probeFailed>>
Next == ProbeOK \/ ProbeBad \/ Crash \/ RunRet \/ Restart \/ Main
Spec == Init /\ [][Next]_vars
\* Always: a failed run is followed by a new run
Restarted == Policy="Always" => pc#"done"
\* Never: when kit exits, the failure is still visible to run.go:255-279
Reported == (Policy="Never" /\ kit /\ pc="done") => phase="failed"
\* Never: kit does not idle after the failure
\* the restart wait (run.go:507-515) is not aborted by the probe of the finished run
WindowSafe == ~(pc="restart" /\ ctx /\ ~kit)
NoIdle == (Policy="Never" /\ pc="done" /\ poison=0) => kit
====
