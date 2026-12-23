---- MODULE ProbeFail ----
(* run.go:476-496 (probe callbacks), 554-583 (end of run), 289-296/249-276 (main loop) *)
CONSTANTS Fix
VARIABLES policy, phase, pill, ctx, proc, graph, exit, timer
v == <<policy,phase,pill,ctx,proc,graph,exit,timer>>
Init == /\ policy \in {"Always","Never"} /\ phase="running" /\ pill=FALSE /\ ctx="live"
        /\ proc="up" /\ graph="live" /\ exit="none" /\ timer=FALSE
\* liveFunc(false): setNodeStatus(failed) ...
CbStatus == /\ proc="up" /\ ctx="live" /\ phase="running" /\ phase'="failed" /\ pill'=TRUE
            /\ UNCHANGED <<policy,ctx,proc,graph,exit,timer>>
\* ... then cancel()
CbCancel == /\ phase="failed" /\ proc="up" /\ ctx="live" /\ ctx'="cancelled"
            /\ UNCHANGED <<policy,phase,pill,proc,graph,exit,timer>>
\* p.Run returned; ctx.Err()==Canceled => "cancelled", return
RunEnds == /\ proc="up" /\ (ctx="cancelled" \/ graph="cancelled") /\ proc'="down"
           /\ IF Fix /\ phase="failed" THEN phase'="failed" /\ timer'=(policy#"Never")
              ELSE phase'="cancelled" /\ timer'=FALSE
           /\ pill'=TRUE /\ UNCHANGED <<policy,ctx,graph,exit>>
Timer == /\ timer /\ graph="live" /\ timer'=FALSE /\ phase'="running" /\ proc'="up" /\ ctx'="live"
         /\ UNCHANGED <<policy,pill,graph,exit>>
Main == /\ pill /\ graph="live" /\ pill'=FALSE
        /\ graph'=IF phase="failed" /\ policy="Never" THEN "cancelled" ELSE graph
        /\ UNCHANGED <<policy,phase,ctx,proc,exit,timer>>
Exit == /\ graph="cancelled" /\ proc="down" /\ exit="none"
        /\ exit'=IF phase="failed" THEN "error" ELSE "ok"
        /\ UNCHANGED <<policy,phase,pill,ctx,proc,graph,timer>>
Next == CbStatus \/ CbCancel \/ RunEnds \/ Timer \/ Main \/ Exit
Spec == Init /\ [][Next]_v /\ WF_v(CbCancel) /\ WF_v(RunEnds) /\ WF_v(Timer) /\ WF_v(Main) /\ WF_v(Exit)
NeverReportsFailure == exit # "ok"
AlwaysRestarts == (policy="Always" /\ proc="down") ~> (proc="up")
NeverTerminates == (policy="Never" /\ proc="down") ~> (exit#"none")
====
