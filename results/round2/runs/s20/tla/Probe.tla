------------------------------ MODULE Probe ------------------------------
\* internal/probe.go probeLoop: counters at lines 19 and 45-56 of the file.
EXTENDS Naturals, Sequences
CONSTANTS FT, ST, MaxProbes, ResetOnSuccess
VARIABLES succ, fail, streak, hist, declared   \* streak = TRUE consecutive failures
vars == <<succ, fail, streak, hist, declared>>
Init == succ=0 /\ fail=0 /\ streak=0 /\ hist= <<>> /\ declared=FALSE
Good == /\ succ' = succ+1 /\ streak' = 0
        /\ fail' = IF ResetOnSuccess THEN 0 ELSE fail
        /\ hist' = Append(hist,"ok")
Bad  == /\ succ' = 0 /\ fail' = fail+1 /\ streak' = streak+1
        /\ hist' = Append(hist,"FAIL")
Next == /\ ~declared /\ Len(hist) < MaxProbes
        /\ (Good \/ Bad)
        /\ declared' = (succ' # ST /\ fail' = FT)
Spec == Init /\ [][Next]_vars
FailedOnlyAfterStreak == declared => streak >= FT
FailedAfterStreak == streak >= FT => declared
==========================================================================
