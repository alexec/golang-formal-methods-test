------------------------------- MODULE Small -------------------------------
(* Small independent models of proc/, probe.go, server.go. Which picks one. *)
EXTENDS Naturals, TLC
CONSTANTS Which, Fixed
VARIABLES a, b, c, d
v == <<a,b,c,d>>
(* cstop: container.go:187-195. a=container state, b=new run pc, c=old stop goroutine pc.  *)
(* Old run ended; dispatch cancels its ctx, which wakes the old stop goroutine (stop finds  *)
(* the container by NAME). d = "killed" if the new run's container is stopped by it.        *)
CInit == a="exited" /\ b="new" /\ c="wake" /\ d="ok"
CNext == \/ b="new" /\ (Fixed => c="end") /\ a'="running" /\ b'="wait" /\ UNCHANGED <<c,d>>
         \/ c="wake" /\ c'="listed" /\ UNCHANGED <<a,b,d>>
         \/ c="listed" /\ c'="end" /\ a'="exited" /\ d'=(IF a="running" THEN "killed" ELSE d) /\ UNCHANGED b
(* kdel: kubernetes.go:242-248. a=resource, b=ctx, c=loop pc, d=last Get result             *)
KInit == a="terminating" /\ b="live" /\ c="loop" /\ d="none"
KNext == \/ b="live" /\ b'="cancelled" /\ UNCHANGED <<a,c,d>>
         \/ a="terminating" /\ a'="gone" /\ UNCHANGED <<b,c,d>>
         \/ c="loop" /\ d'=(IF b="cancelled" THEN "ctxErr" ELSE IF a="gone" THEN "notFound" ELSE "found")
              /\ c'=(IF d'="notFound" \/ (Fixed /\ d'="ctxErr") THEN "done" ELSE "loop") /\ UNCHANGED <<a,b>>
(* host: host.go:37,61-88 with os/exec CommandContext. a=leader, b=child that does not hold *)
(* the pipes and ignores SIGTERM, c=stop goroutine, d=Run/kit                               *)
HInit == a="alive" /\ b="alive" /\ c="wait" /\ d="run"
HNext == \/ a="alive" /\ a'=(IF Fixed THEN "cleanexit" ELSE "SIGKILLed") /\ c#"wait" /\ UNCHANGED <<b,c,d>>
         \/ c="wait" /\ c'="term" /\ UNCHANGED <<a,b,d>>
         \/ c="term" /\ d#"exited" /\ c'="killed" /\ b'="dead" /\ UNCHANGED <<a,d>>
         \/ d="run" /\ a#"alive" /\ (Fixed => c="killed") /\ d'="exited" /\ UNCHANGED <<a,b,c>>
(* sse: server.go:72-80 (/events). a=nodes left to push, b=buffered, c=handler pc           *)
Cap == 100
SInit == a \in {1,100,101} /\ b=0 /\ c="fill" /\ d="up"
SNext == \/ c="fill" /\ a>0 /\ b<Cap /\ a'=a-1 /\ b'=b+1 /\ UNCHANGED <<c,d>>
         \/ c="fill" /\ (a=0 \/ (Fixed /\ b=Cap)) /\ c'="serve" /\ UNCHANGED <<a,b,d>>
         \/ d="up" /\ d'="shutdown" /\ UNCHANGED <<a,b,c>>
         \/ c="serve" /\ d="shutdown" /\ c'="closed" /\ UNCHANGED <<a,b,d>>
(* hung: probe.go:31 http.Get without timeout; the server accepts and never answers.        *)
(* a=failures b=loop pc c=reported                                                          *)
PInit == a=0 /\ b="get" /\ c=FALSE /\ d=0
PNext == \/ b="get" /\ Fixed /\ a'=a+1 /\ b'="sleep" /\ c'=(c \/ a'=3) /\ UNCHANGED d
         \/ b="sleep" /\ a<3 /\ b'="get" /\ UNCHANGED <<a,c,d>>
Init == CASE Which="cstop"->CInit [] Which="kdel"->KInit [] Which="host"->HInit [] Which="sse"->SInit [] Which="hung"->PInit
Next == CASE Which="cstop"->CNext [] Which="kdel"->KNext [] Which="host"->HNext [] Which="sse"->SNext [] Which="hung"->PNext
Spec == Init /\ [][Next]_v /\ WF_v(Next) /\ WF_v(Which="kdel" /\ c="loop" /\ KNext /\ (c'="done" \/ d'#d))
NewRunSurvives == d # "killed"
Terminates == (b="cancelled") ~> (c="done")
Graceful == a # "SIGKILLed"
NoOrphan == ~(d="exited" /\ b="alive")
HandlerEnds == <>(c="closed")
HungDetected == <>(c=TRUE)
=============================================================================
