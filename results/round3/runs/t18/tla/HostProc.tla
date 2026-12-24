------------------------------- MODULE HostProc -------------------------------
(* proc/host.go Run+stop. leader = the exec'd process, kid = a process in its
   group. On cancel two independent goroutines act: os/exec CommandContext
   (default Cancel = Process.Kill, immediate SIGKILL of the leader) and h.stop
   (SIGTERM to the group, sleep grace, SIGKILL to the group). cmd.Wait returns when the
   leader is dead and the output pipe is closed. kit exits when Run returned.
   Grace: ticks; the leader needs Cleanup ticks after TERM to exit cleanly. *)
EXTENDS Integers
CONSTANTS Grace, Cleanup, KidHoldsPipe, KidObeysTerm, ExecKill, WaitStop
VARIABLES leader, kid, term, stop, t, run, kit, cancelled, execK
vars == <<leader,kid,term,stop,t,run,kit,cancelled,execK>>
Init == leader="alive" /\ kid="alive" /\ term=-1 /\ stop="idle" /\ t=0 /\ run="waiting" /\ kit="up" /\ cancelled=FALSE /\ execK=FALSE
Cancel == ~cancelled /\ cancelled'=TRUE /\ UNCHANGED <<leader,kid,term,stop,t,run,kit,execK>>
Exec == /\ ExecKill /\ cancelled /\ kit="up" /\ ~execK /\ run="waiting" /\ execK'=TRUE
        /\ leader'=IF leader="alive" THEN "killed" ELSE leader
        /\ UNCHANGED <<kid,term,stop,t,run,kit,cancelled>>
Term == /\ cancelled /\ kit="up" /\ stop="idle" /\ stop'="sleep" /\ term'=t
        /\ kid'=IF KidObeysTerm THEN "exited" ELSE kid
        /\ UNCHANGED <<leader,t,run,kit,cancelled,execK>>
Kill == /\ stop="sleep" /\ kit="up" /\ t >= term+Grace /\ stop'="done"
        /\ leader'=IF leader="alive" THEN "killed" ELSE leader
        /\ kid'=IF kid="alive" THEN "killed" ELSE kid
        /\ UNCHANGED <<term,t,run,kit,cancelled,execK>>
Clean == /\ leader="alive" /\ term>=0 /\ t>=term+Cleanup /\ leader'="exited"
         /\ UNCHANGED <<kid,term,stop,t,run,kit,cancelled,execK>>
\* urgent steps happen before time passes (best case for the program)
Tick == /\ t<Grace+2 /\ term>=0 /\ ~(leader="alive" /\ t>=term+Cleanup) /\ t'=t+1
        /\ UNCHANGED <<leader,kid,term,stop,run,kit,cancelled,execK>>
Wait == /\ run="waiting" /\ leader#"alive" /\ (KidHoldsPipe => kid#"alive")
        /\ (WaitStop => stop="done") /\ run'="returned"
        /\ UNCHANGED <<leader,kid,term,stop,t,kit,cancelled,execK>>
KitExit == run="returned" /\ kit="up" /\ kit'="exited" /\ UNCHANGED <<leader,kid,term,stop,t,run,cancelled,execK>>
Next == Cancel \/ Exec \/ Term \/ Kill \/ Clean \/ Tick \/ Wait \/ KitExit
Spec == Init /\ [][Next]_vars
GraceKept == leader="killed" => (term>=0 /\ t>=term+Grace)
NoOrphan == kit="exited" => kid#"alive"
=============================================================================
