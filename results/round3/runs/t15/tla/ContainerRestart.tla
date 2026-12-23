--------------------------- MODULE ContainerRestart ---------------------------
\* container.go:190-195,256-283 with run.go:510-518. The container of run 1 has exited by itself. The run's
\* cancel starts a detached stop, which finds the container by name; run 2 reuses the container.
CONSTANT Fix
VARIABLES cont, stop, run2, stoppedRun2
vars == <<cont,stop,run2,stoppedRun2>>
Init == cont="exited" /\ stop="idle" /\ run2="no" /\ stoppedRun2=FALSE
Cancel == stop="idle" /\ stop'="listed" /\ UNCHANGED <<cont,run2,stoppedRun2>>
Stop == stop="listed" /\ stop'="done" /\ stoppedRun2'=(cont="run2") /\ cont'="exited" /\ UNCHANGED run2
Start2 == run2="no" /\ stop#"idle" /\ (Fix => stop="done") /\ run2'="yes" /\ cont'="run2" /\ UNCHANGED <<stop,stoppedRun2>>
Next == Cancel\/Stop\/Start2
Spec == Init /\ [][Next]_vars
Safe == ~stoppedRun2
=============================================================================
