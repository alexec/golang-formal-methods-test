---- MODULE Sema ----
\* run.go:380-468: job J (policy Never) waits for a semaphore; a watch event or Ctrl-C cancels that run.
EXTENDS Naturals
CONSTANT Fixed
VARIABLES r1, r2, phase, sig, kitExit, q
vars == <<r1,r2,phase,sig,kitExit,q>>
Init == r1="acquire" /\ r2="none" /\ phase="waiting" /\ sig=FALSE /\ kitExit=FALSE /\ q=0
WatchEvent == r2="none" /\ ~sig /\ r1="acquire" /\ r2'="lockwait" /\ r1'="cancelled" /\ UNCHANGED <<phase,sig,kitExit,q>>
CtrlC == ~sig /\ sig'=TRUE /\ r1'=(IF r1="acquire" THEN "cancelled" ELSE r1) /\ UNCHANGED <<r2,phase,kitExit,q>>
AcquireErr == /\ r1="cancelled" /\ r1'="end" /\ q'=q+1 /\ phase'=IF Fixed THEN "cancelled" ELSE "failed"
              /\ UNCHANGED <<r2,sig,kitExit>>
R2 == r2="lockwait" /\ r1="end" /\ ~sig /\ r2'="acquire" /\ phase'="waiting" /\ q'=q+1 /\ UNCHANGED <<r1,sig,kitExit>>
Main == q>0 /\ q'=q-1 /\ kitExit'=(kitExit \/ phase="failed") /\ UNCHANGED <<r1,r2,phase,sig>>
Next == WatchEvent \/ CtrlC \/ AcquireErr \/ R2 \/ Main \/ UNCHANGED vars
Spec == Init /\ [][Next]_vars
\* no process ran, so nothing can have failed
NoFalseExit == ~kitExit
NoFalseFailureAtShutdown == (sig /\ r1="end") => phase # "failed"
====
