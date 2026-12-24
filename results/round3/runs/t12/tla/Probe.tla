---- MODULE Probe ----
\* run.go:472-580. One run of a task with a liveness probe, then main's poison handling.
EXTENDS Naturals, Sequences
CONSTANTS Fixed, Policy, Crash  \* Crash: process may exit by itself
VARIABLES pc, phase, runCtx, probe, killed, kit, q, restarted, everFailed
vars == <<pc,phase,runCtx,probe,killed,kit,q,restarted,everFailed>>
Init == /\ pc="running" /\ phase="running" /\ runCtx="live" /\ probe="on" /\ killed=FALSE
        /\ kit="up" /\ q= <<>> /\ restarted=FALSE /\ everFailed=FALSE
\* liveFunc(false): setNodeStatus failed; cancel()
ProbeFail == /\ probe="on" /\ runCtx="live" /\ pc \in {"running","backoff"}
             /\ phase'="failed" /\ everFailed'=TRUE /\ probe'="off" /\ killed'=TRUE
             /\ runCtx'="done" /\ q'=Append(q,"poison") /\ UNCHANGED <<pc,kit,restarted>>
ProcExit == /\ Crash /\ pc="running" /\ runCtx="live" /\ phase'="failed" /\ everFailed'=TRUE
            /\ q'=Append(q,"poison") /\ pc'=(IF Policy="Never" THEN "end" ELSE "backoff")
            /\ UNCHANGED <<runCtx,probe,killed,kit,restarted>>
\* p.Run returned after the cancel (run.go:552): phase cancelled, no restart
Cancelled == /\ pc="running" /\ runCtx="done"
             /\ IF Fixed /\ killed
                THEN /\ phase'="failed" /\ pc'=(IF Policy="Never" THEN "end" ELSE "backoff")
                ELSE phase'="cancelled" /\ pc'="end"
             /\ q'=Append(q,"poison") /\ UNCHANGED <<runCtx,probe,killed,kit,restarted,everFailed>>
\* restart(): select ctx.Done / 3s timer
BackoffDone == /\ pc="backoff" /\ runCtx="done" /\ ~(Fixed /\ killed) /\ pc'="end"
               /\ UNCHANGED <<phase,runCtx,probe,killed,kit,q,restarted,everFailed>>
BackoffFire == /\ pc="backoff" /\ (runCtx="live" \/ (Fixed /\ killed)) /\ pc'="end" /\ restarted'=TRUE
               /\ runCtx'="done" /\ UNCHANGED <<phase,probe,killed,kit,q,everFailed>>
\* main: poison, failed+Never => cancel()
Main == /\ q # <<>> /\ q'=Tail(q) /\ kit'=(IF phase="failed" /\ Policy="Never" THEN "exiting" ELSE kit)
        /\ runCtx'=(IF kit'="exiting" THEN "done" ELSE runCtx)
        /\ UNCHANGED <<pc,phase,probe,killed,restarted,everFailed>>
Next == ProbeFail \/ ProcExit \/ Cancelled \/ BackoffDone \/ BackoffFire \/ Main \/ (pc="end" /\ q= <<>> /\ UNCHANGED vars)
Spec == Init /\ [][Next]_vars /\ WF_vars(Cancelled) /\ WF_vars(BackoffDone \/ BackoffFire) /\ WF_vars(Main)
Restarts == (everFailed /\ Policy # "Never") ~> restarted
\* run.go:259-283: the result is computed from the final phases
FailureReported == (pc="end" /\ q= <<>> /\ everFailed /\ Policy="Never") => (phase="failed")
KitExits == (everFailed /\ Policy="Never") ~> (kit="exiting")
====
