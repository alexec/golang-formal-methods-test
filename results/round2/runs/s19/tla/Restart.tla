------------------------------- MODULE Restart -------------------------------
\* One task, run.go:466-567. runs = number of runs started. No file watch and no shutdown.
EXTENDS Integers
CONSTANTS Policy, HasProbe, LogMayFail, ProcMayFail, MaxRuns,
          FixPolicy, FixProbe, FixLog
VARIABLES pc, phase, cancelled, runs, failedRun, probeUsed
vars == <<pc, phase, cancelled, runs, failedRun, probeUsed>>
\* failedRun: ghost, last run that failed (exit code, failed probe, or log file)
Init == pc = "start" /\ phase = "waiting" /\ cancelled = FALSE /\ runs = 1
        /\ failedRun = 0 /\ probeUsed = FALSE
Fail == phase' = "failed" /\ failedRun' = runs
CreateLog ==                                              \* :510-514
  /\ pc = "start"
  /\ \/ pc' = "proc" /\ phase' = "running" /\ UNCHANGED failedRun
     \/ LogMayFail /\ Fail /\ pc' = IF FixLog THEN "policy" ELSE "ended"
  /\ UNCHANGED <<cancelled, runs, probeUsed>>
ProbeFail ==                                              \* :467-472, :480-483
  /\ HasProbe /\ ~probeUsed /\ ~cancelled /\ pc \in {"proc", "policy", "delay"}
  /\ Fail /\ probeUsed' = TRUE /\ cancelled' = TRUE /\ UNCHANGED <<pc, runs>>
ProcExit ==                                               \* :544-555
  /\ pc = "proc"
  /\ \/ cancelled /\ ~FixProbe /\ phase' = "cancelled" /\ pc' = "ended" /\ UNCHANGED failedRun
     \/ cancelled /\ FixProbe /\ phase' = "failed" /\ pc' = "policy" /\ UNCHANGED failedRun
     \/ ~cancelled /\ ProcMayFail /\ Fail /\ pc' = "policy"
  /\ UNCHANGED <<cancelled, runs, probeUsed>>
CheckPolicy ==                                            \* :560
  /\ pc = "policy"
  /\ pc' = IF Policy = "Always" \/ (FixPolicy /\ Policy = "OnFailure") THEN "delay" ELSE "ended"
  /\ UNCHANGED <<phase, cancelled, runs, failedRun, probeUsed>>
Delay ==                                                  \* :500-508
  /\ pc = "delay"
  /\ \/ cancelled /\ ~FixProbe /\ pc' = "ended"           \* case <-ctx.Done()
     \/ (~cancelled \/ FixProbe) /\ pc' = "restart"       \* case <-time.After
  /\ UNCHANGED <<phase, cancelled, runs, failedRun, probeUsed>>
NewRun ==
  /\ pc = "restart" /\ runs < MaxRuns
  /\ pc' = "start" /\ phase' = "waiting" /\ cancelled' = FALSE /\ runs' = runs + 1
  /\ probeUsed' = FALSE /\ UNCHANGED failedRun
Next == CreateLog \/ ProbeFail \/ ProcExit \/ CheckPolicy \/ Delay \/ NewRun
Spec == Init /\ [][Next]_vars /\ WF_vars(Next)
\* a failed run is always followed by another run
RestartedAfterFailure ==
  \A r \in 1..(MaxRuns - 1) : (failedRun = r) ~> (runs > r)
=============================================================================
