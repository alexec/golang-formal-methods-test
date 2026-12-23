---- MODULE Slot ----
\* A task with a semaphore: run.go:443-451, 499-503, 533-556. Runs are serialised (node.mu).
EXTENDS Naturals
CONSTANTS N, Seats, AllowCancel, AllowLogFail, FixRelease, FixAcquire
VARIABLES cur, pc, cancelled, free, holds, phase, exited, other
vars == <<cur,pc,cancelled,free,holds,phase,exited,other>>
R == 1..N
Init == cur=1 /\ pc="acquire" /\ cancelled=FALSE /\ other \in 0..Seats /\ free=Seats-other /\ holds=[r \in R|->FALSE]
        /\ phase="waiting" /\ exited=FALSE
\* other = seats held by another task, which gives them back in the end
Other == other>0 /\ other'=other-1 /\ free'=free+1 /\ UNCHANGED <<cur,pc,cancelled,holds,phase,exited>>
Cancel == AllowCancel /\ ~cancelled /\ pc \in {"acquire","log","run"} /\ cur<N
          /\ cancelled'=TRUE /\ UNCHANGED <<cur,pc,free,holds,phase,exited>>
End(ph,give) == /\ pc'="end" /\ phase'=ph
                /\ IF give THEN free'=free+1 /\ holds'=[holds EXCEPT ![cur]=FALSE] ELSE UNCHANGED <<free,holds>>
                /\ UNCHANGED <<cur,cancelled,exited>>
Acquire == pc="acquire" /\ free>0 /\ ~cancelled /\ free'=free-1 /\ holds'=[holds EXCEPT ![cur]=TRUE] /\ pc'="log"
           /\ UNCHANGED <<cur,cancelled,phase,exited>>
AcquireErr == pc="acquire" /\ cancelled /\ End(IF FixAcquire THEN "cancelled" ELSE "failed", FALSE)
LogFail == AllowLogFail /\ pc="log" /\ End("failed", FixRelease)
LogOk == pc="log" /\ pc'="run" /\ phase'="running" /\ UNCHANGED <<cur,cancelled,free,holds,exited>>
RunCancelled == pc="run" /\ cancelled /\ End("cancelled", FixRelease)
RunOk == pc="run" /\ ~cancelled /\ End("succeeded", TRUE)
RunErr == pc="run" /\ ~cancelled /\ ~AllowCancel /\ End("failed", TRUE)
\* the queued newer run takes node.mu
NextRun == pc="end" /\ cur<N /\ cur'=cur+1 /\ pc'="acquire" /\ cancelled'=FALSE /\ phase'="waiting"
           /\ UNCHANGED <<free,holds,exited>>
\* the main loop handles the poison pill, run.go:283-285, restartPolicy Never
Pill == phase="failed" /\ ~exited /\ exited'=TRUE /\ UNCHANGED <<cur,pc,cancelled,free,holds,phase>>
Mine == Cancel\/Acquire\/AcquireErr\/LogFail\/LogOk\/RunCancelled\/RunOk\/RunErr\/NextRun\/Pill
Next == Other \/ (Mine /\ UNCHANGED other)
Spec == Init /\ [][Next]_vars /\ WF_vars(Other) /\ WF_vars((Acquire\/AcquireErr\/LogOk\/RunCancelled\/RunOk\/NextRun) /\ UNCHANGED other)
SlotReturned == \A r \in R : (r<cur \/ (r=cur /\ pc="end")) => ~holds[r]
\* no task ever really failed, so a mere re-run must not end the workflow
RerunNoExit == ~exited
LastRunEnds == <>(cur=N /\ pc="end")
====
