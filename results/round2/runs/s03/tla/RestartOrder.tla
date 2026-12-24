----------------------------- MODULE RestartOrder -----------------------------
\* Job a (restartPolicy Always) with child c: run.go:560-566, restart() before queueChildren().
EXTENDS Naturals, Sequences
CONSTANT FixOrder
VARIABLES phase, old, new, ev, started, dropped
vars == <<phase,old,new,ev,started,dropped>>
\* old = goroutine of the run that has just succeeded; new = its replacement
Init == phase="succeeded" /\ old="s1" /\ new="none" /\ ev= <<>> /\ started=FALSE /\ dropped=FALSE
Old1 == old="s1" /\ old'="s2" /\ ev'=Append(ev, IF FixOrder THEN "c" ELSE "a") /\ UNCHANGED <<phase,new,started,dropped>>
Old2 == old="s2" /\ old'="unlock" /\ ev'=Append(ev, IF FixOrder THEN "a" ELSE "c") /\ UNCHANGED <<phase,new,started,dropped>>
Old3 == old="unlock" /\ old'="done" /\ UNCHANGED <<phase,new,ev,started,dropped>>
New1 == new="lock" /\ old="done" /\ new'="run" /\ phase'="waiting" /\ UNCHANGED <<old,ev,started,dropped>>
New2 == new="run" /\ phase="waiting" /\ phase'="running" /\ UNCHANGED <<old,new,ev,started,dropped>>
Main == /\ ev # <<>> /\ ev'=Tail(ev)
        /\ IF Head(ev)="a" THEN new'="lock" /\ UNCHANGED <<phase,old,started,dropped>>
           ELSE /\ IF phase="succeeded" THEN started'=TRUE /\ UNCHANGED dropped
                                         ELSE dropped'=TRUE /\ UNCHANGED started
                /\ UNCHANGED <<phase,old,new>>
Next == Old1 \/ Old2 \/ Old3 \/ New1 \/ New2 \/ Main
Spec == Init /\ [][Next]_vars
ChildNotDropped == ~dropped
\* c must be started before a's next run is dispatched
ChildBeforeRestart == new # "none" => started
===============================================================================
