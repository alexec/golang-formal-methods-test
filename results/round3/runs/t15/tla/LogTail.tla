------------------------------- MODULE LogTail -------------------------------
\* server.go:125-154 tail keeps its offset; run.go:520 os.Create truncates on each run.
EXTENDS Naturals
CONSTANT Fix
VARIABLES size, off, run, missed
vars == <<size,off,run,missed>>
Init == size=0 /\ off=0 /\ run=1 /\ missed=FALSE
Write == size<3 /\ size'=size+1 /\ UNCHANGED <<off,run,missed>>
Truncate == run=1 /\ run'=2 /\ size'=0 /\ UNCHANGED <<off,missed>>
Poll ==
        /\ missed'=(missed \/ (~Fix /\ size>0 /\ size<off))
        /\ off'=(IF size>off \/ (Fix /\ size<off) THEN size ELSE off) /\ UNCHANGED <<size,run>>
Next == Write\/Truncate\/Poll
Spec == Init /\ [][Next]_vars
AllOutputShown == ~missed
=============================================================================
