------------------------------- MODULE Sema -------------------------------
\* Task A (restartPolicy Never) waits for a semaphore that another task holds. A file watched
\* by A changes. run.go:374, :389-402, :453-459, :288-291. No process of A ever runs or fails.
EXTENDS Integers, Sequences
CONSTANT FixSema
VARIABLES phase, run, active, pc, events, watched, exited
vars == <<phase, run, active, pc, events, watched, exited>>
Init == phase = "pending" /\ run = 0 /\ active = 0 /\ pc = "idle" /\ events = <<"A">>
        /\ watched = FALSE /\ exited = FALSE
Main == /\ ~exited /\ events # <<>> /\ events' = Tail(events)
        /\ IF Head(events) = "A" THEN run' = run + 1 /\ UNCHANGED exited
           ELSE exited' = (phase = "failed") /\ UNCHANGED run
        /\ UNCHANGED <<phase, active, pc, watched>>
Lock == /\ pc = "idle" /\ active < run /\ active' = run /\ pc' = "acquire"
        /\ phase' = "waiting" /\ events' = Append(events, "pill")
        /\ UNCHANGED <<run, watched, exited>>
AcquireErr == /\ pc = "acquire" /\ active < run /\ pc' = "idle"
              /\ phase' = IF FixSema THEN "cancelled" ELSE "failed"
              /\ events' = Append(events, "pill") /\ UNCHANGED <<run, active, watched, exited>>
Watch == /\ ~watched /\ run > 0 /\ watched' = TRUE /\ events' = Append(events, "A")
         /\ UNCHANGED <<phase, run, active, pc, exited>>
Next == Main \/ Lock \/ AcquireErr \/ Watch
Spec == Init /\ [][Next]_vars
NoSpuriousExit == ~exited
=============================================================================
