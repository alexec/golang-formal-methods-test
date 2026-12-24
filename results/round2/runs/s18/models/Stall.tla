---- MODULE Stall ----
\* task_node.go:53-78, verified/phase/phase.go:8-17, run.go:291-298. Service with a readiness probe.
\* Messages are modelled as word sequences.
EXTENDS Naturals, Sequences
CONSTANTS FixUnstall, FixStalled
VARIABLES phase, msg, passed, last
vars == <<phase, msg, passed, last>>
Init == phase="starting" /\ msg = <<"service","starting">> /\ passed=FALSE /\ last="start"
HasSuffix(m,w) == Len(m)>0 /\ m[Len(m)]=w
HasPrefix(m,w) == Len(m)>0 /\ m[1]=w
MarkStalled == phase \in {"starting","running"} /\ phase'="stalled" /\ last'="quiet"
   /\ msg' = <<phase,"with","no","output","for","30s","or","more">> /\ UNCHANGED passed
Unstall == phase="stalled" /\ last'="output" /\ msg' = <<"output","received">> /\ UNCHANGED passed
   /\ phase' = IF (IF FixUnstall THEN HasPrefix(msg,"starting") ELSE HasSuffix(msg,"starting"))
               THEN "starting" ELSE "running"
ProbeOk == phase \in {"starting","running","stalled"} /\ ~passed /\ passed'=TRUE /\ phase'="running"
   /\ msg' = <<"readiness","probe","succeeded">> /\ last'="probe"
Next == MarkStalled \/ Unstall \/ ProbeOk
Spec == Init /\ [][Next]_vars
Up == \/ phase="running"
      \/ phase="stalled" /\ (IF FixStalled THEN ~HasPrefix(msg,"starting") ELSE TRUE)  \* phase.go:10, run.go:294
OutputNotReady == last="output" /\ Up => passed
QuietNotReady  == last="quiet" /\ Up => passed
====
