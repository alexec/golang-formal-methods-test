---- MODULE AfterExit ----
(* run.go:561-585 + probe.go: the run context lives until the hook ends, so probes go on.
   A probe also dials without ctx, so a result can arrive after the run ended. *)
EXTENDS Naturals
CONSTANTS Fix, Kind   \* Kind: "liveness" (job exits 0, long hook) or "readiness" (service crashes)
VARIABLES phase, proc, pc, ctx, dial, fails, timer, procs
v == <<phase,proc,pc,ctx,dial,fails,timer,procs>>
Init == phase="running" /\ proc="up" /\ pc="run" /\ ctx="live" /\ dial="-" /\ fails=0 /\ timer=FALSE /\ procs=1
ProcExit == /\ proc="up" /\ proc'="down" /\ pc'="hook"
            /\ phase'=IF Kind="liveness" THEN "succeeded" ELSE "failed"
            /\ ctx'=(IF Fix THEN "cancelled" ELSE ctx) /\ UNCHANGED <<dial,fails,timer,procs>>
HookEnd == /\ pc="hook" /\ pc'="end" /\ ctx'="cancelled" /\ timer'=(Kind="readiness")
           /\ UNCHANGED <<phase,proc,dial,fails,procs>>
Dial == ctx="live" /\ dial="-" /\ dial'=(IF proc="up" THEN "ok" ELSE "bad") /\ UNCHANGED <<phase,proc,pc,ctx,fails,timer,procs>>
Callback == /\ dial#"-" /\ dial'="-"
            /\ IF Fix /\ ctx="cancelled" THEN UNCHANGED <<phase,fails>>
               ELSE IF dial="ok" THEN fails'=0 /\ phase'=(IF Kind="readiness" THEN "running" ELSE phase)
               ELSE fails'=(IF fails<2 THEN fails+1 ELSE 2) /\ phase'=(IF fails'=2 THEN "failed" ELSE phase)
            /\ UNCHANGED <<proc,pc,ctx,timer,procs>>
Timer == /\ timer /\ timer'=FALSE
         /\ IF phase \in {"failed","succeeded"} /\ procs<3
            THEN phase'="running" /\ proc'="up" /\ pc'="run" /\ ctx'="live" /\ procs'=procs+1 /\ fails'=0
            ELSE UNCHANGED <<phase,proc,pc,ctx,procs,fails>>
         /\ UNCHANGED dial
Next == ProcExit \/ HookEnd \/ Dial \/ Callback \/ Timer
Spec == Init /\ [][Next]_v /\ WF_v(HookEnd) /\ WF_v(Timer) /\ WF_v(Callback)
ExitZeroStaysSucceeded == (Kind="liveness" /\ proc="down") => phase="succeeded"
CrashRestarts == (proc="down" /\ procs=1) ~> (proc="up")
====
