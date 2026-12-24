---- MODULE HostWait ----
\* proc/host.go Run/stop + os/exec Wait/watchCtx/awaitGoroutines (WaitDelay=0).
\* The leader (sh) may exit while a background child still holds the stdout pipe.
EXTENDS Naturals
CONSTANT Fixed   \* TRUE: group is signalled on ctx done whatever the leader does
VARIABLES leader, child, ctx, watcher, wait
vars == <<leader, child, ctx, watcher, wait>>
Init == /\ leader = "run" /\ child = "run" /\ ctx = "live"
        /\ watcher = "armed" /\ wait = "proc"
LeaderExit == leader = "run" /\ leader' = "dead" /\ UNCHANGED <<child,ctx,watcher,wait>>
CtxCancel == ctx = "live" /\ ctx' = "done" /\ UNCHANGED <<leader,child,watcher,wait>>
\* watchCtx: case <-ctx.Done() -> Cancel -> stop(-pid): kills the whole group
WatchCancel == /\ watcher = "armed" /\ ctx = "done" /\ watcher' = "sent"
               /\ leader' = "dead" /\ child' = "dead" /\ UNCHANGED <<ctx,wait>>
\* Wait: Process.Wait returned; receives ctxResult; an armed watcher retires
WaitProc == /\ wait = "proc" /\ leader = "dead" /\ wait' = "pipes"
            /\ watcher' = (IF Fixed /\ watcher = "armed" THEN "armed" ELSE "retired")
            /\ UNCHANGED <<leader,child,ctx>>
\* awaitGoroutines(nil): blocks until EOF on the pipes
WaitPipes == wait = "pipes" /\ child = "dead" /\ wait' = "returned" /\ UNCHANGED <<leader,child,ctx,watcher>>
Next == LeaderExit \/ CtxCancel \/ WatchCancel \/ WaitProc \/ WaitPipes \/ (wait = "returned" /\ UNCHANGED vars)
Spec == Init /\ [][Next]_vars /\ WF_vars(WatchCancel) /\ WF_vars(WaitProc) /\ WF_vars(WaitPipes)
StopTerminates == (ctx = "done") ~> (wait = "returned")
NoOrphan == (ctx = "done") ~> (child = "dead")
====
