---- MODULE HostStop ----
\* proc/host.go:35,56-62,65-81; os/exec Cmd.Cancel defaults to Process.Kill (exec.go:501).
\* The leader needs time after SIGTERM. A child in the group ignores SIGTERM and has its own stdout.
CONSTANT Fixed
VARIABLES ctx, leader, child, term, grace, killed, exited
vars == <<ctx,leader,child,term,grace,killed,exited>>
Init == ctx=FALSE /\ leader="up" /\ child="up" /\ term=FALSE /\ grace=FALSE /\ killed=FALSE /\ exited=FALSE
Cancel == ~ctx /\ ctx'=TRUE /\ UNCHANGED <<leader,child,term,grace,killed,exited>>
ExecKill == ~Fixed /\ ctx /\ leader="up" /\ ~exited /\ leader'="sigkill" /\ UNCHANGED <<ctx,child,term,grace,killed,exited>>
Term == ctx /\ ~term /\ ~exited /\ term'=TRUE /\ UNCHANGED <<ctx,leader,child,grace,killed,exited>>
Clean == term /\ leader="up" /\ ~grace /\ leader'="clean" /\ UNCHANGED <<ctx,child,term,grace,killed,exited>>
Grace == term /\ ~grace /\ ~exited /\ grace'=TRUE /\ UNCHANGED <<ctx,leader,child,term,killed,exited>>
Kill == grace /\ ~killed /\ ~exited /\ killed'=TRUE /\ child'="dead" /\ leader'=(IF leader="up" THEN "timeout" ELSE leader) /\ UNCHANGED <<ctx,term,grace,exited>>
\* cmd.Wait returns, wg reaches 0, kit returns; the stop goroutine is not joined
Exit == ctx /\ leader#"up" /\ ~exited /\ (Fixed => killed) /\ exited'=TRUE /\ UNCHANGED <<ctx,leader,child,term,grace,killed>>
Next == Cancel \/ ExecKill \/ Term \/ Clean \/ Grace \/ Kill \/ Exit
Spec == Init /\ [][Next]_vars
GraceGiven == leader="sigkill" => grace
NoOrphan == exited => child="dead"
====
