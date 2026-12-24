---- MODULE StaleProbe ----
\* probe.go:20-57 (ctx checked before the dial only) ; run.go:479-482
CONSTANT Fixed
VARIABLES probe, ctx, run, phase, childStarted, newReady
v == <<probe,ctx,run,phase,childStarted,newReady>>
Init == probe="check" /\ ctx=FALSE /\ run="old" /\ phase="starting" /\ childStarted=FALSE /\ newReady=FALSE
Check == probe="check" /\ probe'=(IF ctx THEN "end" ELSE "dialled") /\ UNCHANGED <<ctx,run,phase,childStarted,newReady>>
Rerun == ~ctx /\ ctx'=TRUE /\ UNCHANGED <<probe,run,phase,childStarted,newReady>>
NewRun == ctx /\ run="old" /\ run'="new" /\ phase'="starting" /\ UNCHANGED <<probe,ctx,childStarted,newReady>>
Callback == probe="dialled" /\ probe'="end" /\ (IF Fixed /\ ctx THEN UNCHANGED phase ELSE phase'="running") /\ UNCHANGED <<ctx,run,childStarted,newReady>>
Next == Check \/ Rerun \/ NewRun \/ Callback
Spec == Init /\ [][Next]_v
NewRunNotReadyEarly == run="new" /\ ~newReady => phase#"running"
====
