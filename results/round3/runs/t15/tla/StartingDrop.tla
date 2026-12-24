----------------------------- MODULE StartingDrop -----------------------------
\* run.go:376-383: an event for a task in "starting" is dropped, after record().
EXTENDS Naturals
CONSTANT Fix
VARIABLES file, loaded, phase, ev
vars == <<file,loaded,phase,ev>>
Init == file=1 /\ loaded=0 /\ phase="waiting" /\ ev=0
Exec == phase="waiting" /\ loaded'=file /\ phase'="starting" /\ UNCHANGED <<file,ev>>
Edit == file=1 /\ file'=2 /\ ev'=1 /\ UNCHANGED <<loaded,phase>>
Main ==
        /\ ev=1 /\ ev'=0
        /\ phase'=(IF phase="running" \/ (Fix /\ phase="starting") THEN "waiting" ELSE phase)
        /\ UNCHANGED <<file,loaded>>
Ready == phase="starting" /\ phase'="running" /\ UNCHANGED <<file,loaded,ev>>
Next == Exec\/Edit\/Main\/Ready
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
Fresh == (phase="running" /\ ev=0) => loaded=file
=============================================================================
