---- MODULE HostStop ----
\* host.go:35 CommandContext + host.go:57-88. leader = the task process, child = another
\* member of its process group that ignores SIGTERM and does not hold the stdout pipe.
CONSTANTS CtxKills, KillGroup
VARIABLES leader, child, ctxDone, termed, grace, stop, how
vars == <<leader, child, ctxDone, termed, grace, stop, how>>
Init == leader = "up" /\ child = "up" /\ ctxDone = FALSE /\ termed = FALSE /\ grace = FALSE /\ stop = "idle" /\ how = "-"
Cancel == ~ctxDone /\ ctxDone' = TRUE /\ UNCHANGED <<leader, child, termed, grace, stop, how>>
\* os/exec watchCtx: Process.Kill() on ctx.Done
ExecKill == CtxKills /\ ctxDone /\ leader = "up" /\ leader' = "dead" /\ how' = "KILL" /\ UNCHANGED <<child, ctxDone, termed, grace, stop>>
Term == ctxDone /\ stop = "idle" /\ stop' = "wait" /\ termed' = TRUE /\ UNCHANGED <<leader, child, ctxDone, grace, how>>
LeaderExits == termed /\ leader = "up" /\ leader' = "dead" /\ how' = "handled TERM" /\ UNCHANGED <<child, ctxDone, termed, grace, stop>>
GraceOver == stop = "wait" /\ ~grace /\ grace' = TRUE /\ UNCHANGED <<leader, child, ctxDone, termed, stop, how>>
ExitedSeen == stop = "wait" /\ leader = "dead" /\ ~KillGroup /\ stop' = "done" /\ UNCHANGED <<leader, child, ctxDone, termed, grace, how>>
KillAll == stop = "wait" /\ grace /\ stop' = "done" /\ child' = "dead" /\ leader' = "dead"
           /\ how' = (IF leader = "up" THEN "KILL" ELSE how) /\ UNCHANGED <<ctxDone, termed, grace>>
Next == Cancel \/ ExecKill \/ Term \/ LeaderExits \/ GraceOver \/ ExitedSeen \/ KillAll
Spec == Init /\ [][Next]_vars
GraceGiven == how = "KILL" => grace
NoSurvivor == stop = "done" => child = "dead"
====
