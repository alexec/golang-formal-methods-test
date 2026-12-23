---- MODULE StaleRun ----
(* run.go:571-584: run 1 releases the lock, runs its hook; an edit starts run 2; run 1 then
   still calls queueChildren. *)
EXTENDS Naturals, Sequences
CONSTANTS Fix
VARIABLES pc1, run2, phase, gen, q, seen, starts, startsSinceRun2
v == <<pc1,run2,phase,gen,q,seen,starts,startsSinceRun2>>
Init == pc1="hook" /\ run2="no" /\ phase="succeeded" /\ gen=0 /\ q= <<>> /\ seen=0 /\ starts=0 /\ startsSinceRun2=0
Edit == run2="no" /\ run2'="run" /\ phase'="running" /\ UNCHANGED <<pc1,gen,q,seen,starts,startsSinceRun2>>
Run2Done == run2="run" /\ run2'="done" /\ phase'="succeeded" /\ gen'=gen+1 /\ q'=Append(q,2) /\ UNCHANGED <<pc1,seen,starts,startsSinceRun2>>
Hook1Done == /\ pc1="hook" /\ pc1'="end"
             /\ IF Fix /\ run2#"no" THEN UNCHANGED <<gen,q>> ELSE gen'=gen+1 /\ q'=Append(q,1)
             /\ UNCHANGED <<run2,phase,seen,starts,startsSinceRun2>>
Main == /\ q# <<>> /\ q'=Tail(q)
        /\ IF phase="succeeded" /\ (starts=0 \/ gen>seen)
           THEN starts'=starts+1 /\ seen'=gen /\ startsSinceRun2'=startsSinceRun2+(IF run2="done" THEN 1 ELSE 0)
           ELSE UNCHANGED <<starts,seen,startsSinceRun2>>
        /\ UNCHANGED <<pc1,run2,phase,gen>>
Next == Edit \/ Run2Done \/ Hook1Done \/ Main
Spec == Init /\ [][Next]_v
OneStartPerLatestRun == startsSinceRun2 <= 1
====
