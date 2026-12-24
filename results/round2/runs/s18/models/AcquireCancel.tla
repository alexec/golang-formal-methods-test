---- MODULE AcquireCancel ----
\* run.go:443-449 with main loop 272-287. Job T (restartPolicy Never) waits for a semaphore held by
\* another task. A watched file changes: run 2 is requested, run 1 is cancelled while in Acquire.
EXTENDS Naturals
CONSTANT Fixed   \* Fixed: a cancelled Acquire reports "cancelled"
VARIABLES r1, r2, phase, pills, wf
vars == <<r1, r2, phase, pills, wf>>
Init == r1="acquire" /\ r2="none" /\ phase="waiting" /\ pills=0 /\ wf="up"
Rerun == r2="none" /\ r2'="queued" /\ UNCHANGED <<r1,phase,pills,wf>>
AcqErr == r1="acquire" /\ r2="queued" /\ r1'="ending" /\ pills'=pills+1
          /\ phase'=(IF Fixed THEN "cancelled" ELSE "failed") /\ UNCHANGED <<r2,wf>>
Unlock == r1="ending" /\ r1'="end" /\ UNCHANGED <<r2,phase,pills,wf>>
Run2 == r2="queued" /\ r1="end" /\ r2'="acquire" /\ phase'="waiting" /\ UNCHANGED <<r1,pills,wf>>
Pill == pills>0 /\ wf="up" /\ pills'=pills-1 /\ wf'=(IF phase="failed" THEN "aborted" ELSE "up")
        /\ UNCHANGED <<r1,r2,phase>>
Next == Rerun \/ AcqErr \/ Unlock \/ Run2 \/ Pill
Spec == Init /\ [][Next]_vars
NotAborted == wf="up"
====
