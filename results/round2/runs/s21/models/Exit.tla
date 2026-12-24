---- MODULE Exit ----
\* The poison-pill exit rule, run.go:273-313, for one requested task, all combinations;
\* also the Type spelling documented at task.go:37 against task_type.go:6-7.
CONSTANTS Dummy
VARIABLES type, pol, phase
Init == type \in {"Job","Service","job","service"} /\ pol \in {"Always","OnFailure","Never"}
  /\ phase \in {"pending","waiting","starting","running","stalled","succeeded","skipped","failed","cancelled"}
Next == UNCHANGED <<type,pol,phase>>
Complete == phase \in {"succeeded","skipped"} \/ (phase \in {"running","stalled"} /\ type = "Service")
ExitsOk == Complete /\ pol # "Always"
CodeBlocked == IF phase \in {"running","stalled"} THEN type = "Job" ELSE phase \notin {"succeeded","skipped"}
LiveServiceIsNotFinished == ExitsOk => phase \notin {"running","stalled"}
RunningJobBlocks == (type \in {"Job","job"} /\ phase = "running") => CodeBlocked
RunningServiceCompletes == (type \in {"Service","service"} /\ phase = "running") => Complete
====
