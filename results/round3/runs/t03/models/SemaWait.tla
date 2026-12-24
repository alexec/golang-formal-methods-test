---- MODULE SemaWait ----
(* run.go:383 doCancel, 463-472 semaphore, 289-296 main loop. No process ever fails here. *)
EXTENDS Naturals
CONSTANTS Fix
VARIABLES run, ctx1, phase, pill, graph, ended, why
v == <<run,ctx1,phase,pill,graph,ended,why>>
Init == run=1 /\ ctx1="live" /\ phase="waiting" /\ pill=FALSE /\ graph="live" /\ ended=FALSE /\ why="-"
FileChange == /\ run=1 /\ graph="live" /\ run'=2 /\ ctx1'="cancelled" /\ why'="file"
              /\ UNCHANGED <<phase,pill,graph,ended>>
CtrlC == /\ graph="live" /\ graph'="cancelled" /\ ctx1'="cancelled" /\ why'="ctrl-c"
         /\ UNCHANGED <<run,phase,pill,ended>>
AcquireErr == /\ ctx1="cancelled" /\ ~ended /\ ended'=TRUE /\ pill'=TRUE
              /\ phase'=IF Fix THEN "cancelled" ELSE "failed"
              /\ UNCHANGED <<run,ctx1,graph,why>>
Main == /\ pill /\ graph="live" /\ pill'=FALSE
        /\ IF phase="failed" THEN graph'="cancelled-failed" ELSE UNCHANGED graph
        /\ UNCHANGED <<run,ctx1,phase,ended,why>>
Next == FileChange \/ CtrlC \/ AcquireErr \/ Main
Spec == Init /\ [][Next]_v
EditDoesNotKillGraph == graph # "cancelled-failed"
InterruptIsNotFailure == ~(graph="cancelled" /\ why="ctrl-c" /\ run=1 /\ ended /\ phase="failed")
====
