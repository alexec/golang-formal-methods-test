---- MODULE ProbeRestart ----
\* run.go:470-489 (probe callbacks), 503-511 (restart), 547-572 (after Run), 290-294 (Never exits), 249-274 (result)
\* probe.go:20-59.   Policy = "Always" | "Never"
CONSTANTS Fixed, Policy, Crash   \* Crash: the process may exit by itself
VARIABLES pc, phase, ctxDone, probeFailed, restarted, sawFail, kitExit
v == <<pc,phase,ctxDone,probeFailed,restarted,sawFail,kitExit>>
Init == pc="run" /\ phase="running" /\ ctxDone=FALSE /\ probeFailed=FALSE /\ restarted=FALSE /\ sawFail=FALSE /\ kitExit="no"
\* probeLoop keeps running until ctx is done, also after the process has exited
ProbeFail == ~ctxDone /\ ~probeFailed /\ pc \in {"run","sleep"} /\ (Fixed => pc="run")
   /\ (Crash => pc="sleep") /\ probeFailed'=TRUE /\ phase'="failed" /\ ctxDone'=TRUE /\ UNCHANGED <<pc,restarted,sawFail,kitExit>>
MainPill == phase="failed" /\ Policy="Never" /\ sawFail'=TRUE /\ ctxDone'=TRUE /\ UNCHANGED <<pc,phase,probeFailed,restarted,kitExit>>
SelfExit == Crash /\ pc="run" /\ ~ctxDone /\ phase'="failed" /\ pc'=(IF Policy="Never" THEN "done" ELSE "sleep") /\ UNCHANGED <<ctxDone,probeFailed,restarted,sawFail,kitExit>>
Killed == pc="run" /\ ctxDone /\ IF Fixed /\ probeFailed
     THEN phase'="failed" /\ pc'=(IF Policy="Never" THEN "done" ELSE "sleep") /\ UNCHANGED <<ctxDone,probeFailed,restarted,sawFail,kitExit>>
     ELSE phase'="cancelled" /\ pc'="done" /\ UNCHANGED <<ctxDone,probeFailed,restarted,sawFail,kitExit>>
SleepDone == pc="sleep" /\ (~ctxDone \/ Fixed) /\ restarted'=TRUE /\ pc'="done" /\ UNCHANGED <<phase,ctxDone,probeFailed,sawFail,kitExit>>
SleepCancelled == pc="sleep" /\ ctxDone /\ ~Fixed /\ pc'="done" /\ UNCHANGED <<phase,ctxDone,probeFailed,restarted,sawFail,kitExit>>
Exit == pc="done" /\ sawFail /\ kitExit="no" /\ kitExit'=(IF phase="failed" THEN "error" ELSE "ok") /\ UNCHANGED <<pc,phase,ctxDone,probeFailed,restarted,sawFail>>
Next == ProbeFail \/ MainPill \/ SelfExit \/ Killed \/ SleepDone \/ SleepCancelled \/ Exit
Spec == Init /\ [][Next]_v
FailedServiceRestarts == Policy="Always" /\ pc="done" => restarted
FailureIsReported == kitExit # "ok"
====
