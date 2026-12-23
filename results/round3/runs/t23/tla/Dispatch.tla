---- MODULE Dispatch ----
\* Main loop dispatch of child C (run.go:343-385, dispatch.go, phase.go) against
\* parents whose goroutines emit the exact step order of run.go:418-502, 548-574.
EXTENDS Naturals, Sequences
CONSTANTS Script, Jobs
P == DOMAIN Script
VARIABLES ip, phase, ready, gen, q, last, starts, early
vars == <<ip, phase, ready, gen, q, last, starts, early>>
NoRun == [p \in P |-> 99]
Init == /\ ip = [p \in P |-> 1] /\ phase = [p \in P |-> "waiting"] /\ ready = [p \in P |-> FALSE]
        /\ gen = [p \in P |-> 0] /\ q = <<>> /\ last = NoRun /\ starts = 0 /\ early = FALSE
Phases == {"starting","running","stalled","succeeded","failed"}
Step(p) == /\ ip[p] <= Len(Script[p])
  /\ LET s == Script[p][ip[p]] IN
     /\ ip' = [ip EXCEPT ![p] = @ + 1]
     /\ phase' = IF s \in Phases THEN [phase EXCEPT ![p] = s] ELSE IF s = "succeeded+gen" THEN [phase EXCEPT ![p] = "succeeded"] ELSE phase
     /\ ready' = IF s = "READY" \/ s = "succeeded" \/ s = "succeeded+gen" THEN [ready EXCEPT ![p] = TRUE] ELSE ready
     /\ gen' = IF s \in {"gen", "succeeded+gen"} THEN [gen EXCEPT ![p] = @ + 1] ELSE gen
     /\ q' = IF s = "send" THEN Append(q, "C") ELSE q
  /\ UNCHANGED <<last, starts, early>>
Blocked(p) == CASE phase[p] \in {"running","stalled"} -> p \in Jobs
                [] phase[p] \in {"succeeded","skipped"} -> FALSE
                [] OTHER -> TRUE
Fresh == last = NoRun \/ \E p \in P : gen[p] > last[p]
Main == /\ q # <<>> /\ q' = Tail(q)
        /\ IF (\E p \in P : Blocked(p)) \/ ~Fresh THEN UNCHANGED <<last, starts, early>>
           ELSE /\ last' = gen /\ starts' = starts + 1 /\ early' = (early \/ \E p \in P : ~ready[p])
        /\ UNCHANGED <<ip, phase, ready, gen>>
Next == Main \/ \E p \in P : Step(p)
Spec == Init /\ [][Next]_vars
StartedOnce == starts <= 1
NotEarly == ~early
JobEnd == <<"running", "succeeded", "gen", "send">>
JobEndFixed == <<"running", "succeeded+gen", "send">>
\* two jobs; the onSuccess hook runs between "succeeded" and "gen"
S_Hook == [A |-> JobEnd, B |-> JobEnd]
S_HookFixed == [A |-> JobEndFixed, B |-> JobEndFixed]
\* service without ports, restartPolicy OnFailure/Never, exits 0
S_Exit0 == [A |-> <<"running", "READY", "gen", "send", "succeeded", "gen", "send">>]
S_Exit0Fixed == [A |-> <<"running", "READY", "gen", "send", "succeeded">>]
\* service with a readinessProbe but no ports
S_NoPorts == [A |-> <<"running", "gen", "send", "READY", "running", "gen", "send">>]
S_NoPortsFixed == [A |-> <<"starting", "READY", "running", "gen", "send">>]
\* one failed probe, below the failure threshold, between two good ones
S_Flap == [A |-> <<"starting", "READY", "running", "gen", "send", "oneProbeFails", "running", "gen", "send">>]
S_FlapFixed == [A |-> <<"starting", "READY", "running", "gen", "send", "oneProbeFails">>]
\* silent service passes the stall timeout while "starting"; B is a job
S_Stall == [A |-> <<"starting", "stalled", "READY", "running", "gen", "send">>, B |-> JobEnd]
S_StallFixed == [A |-> <<"starting", "READY", "running", "gen", "send">>, B |-> JobEnd]
====
