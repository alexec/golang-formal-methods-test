---- MODULE Ready ----
\* Service A, job B, child C depends on both. run.go:343-353,415-423,464-487,508-516; task_node.go:53-78; phase.go
EXTENDS Naturals, Sequences
CONSTANTS HasPorts, FixUnstall, FixStalled, FixNoPorts, AllowOutput
VARIABLES phase, msg, passed, b, childEv, childRan
vars == <<phase,msg,passed,b,childEv,childRan>>
Init == /\ passed=FALSE /\ b="running" /\ childRan=FALSE /\ msg= <<>>
        /\ IF HasPorts \/ FixNoPorts THEN phase="starting" /\ childEv=FALSE   \* run.go:479
           ELSE phase="running" /\ childEv=TRUE                             \* run.go:481-482
\* message = "<phase> with no output for 30s or more", as words
Stall == phase \in {"starting","running"} /\ msg'= <<phase,"with","no","output","for","30s","or","more">>
         /\ phase'="stalled" /\ UNCHANGED <<passed,b,childEv,childRan>>
WasStarting == IF FixUnstall THEN msg[1]="starting" ELSE msg[Len(msg)]="starting"
Output == AllowOutput /\ phase="stalled" /\ phase'=(IF WasStarting THEN "starting" ELSE "running")
          /\ msg'= <<"output","received">> /\ UNCHANGED <<passed,b,childEv,childRan>>
Probe == ~passed /\ passed'=TRUE /\ phase'="running" /\ childEv'=TRUE /\ msg'= <<"probe">> /\ UNCHANGED <<b,childRan>>
BDone == b="running" /\ b'="succeeded" /\ childEv'=TRUE /\ UNCHANGED <<phase,msg,passed,childRan>>
ABlocked == CASE phase="running" -> FALSE
              [] phase="stalled" -> FixStalled /\ msg[1]="starting"
              [] OTHER -> TRUE
Main == childEv /\ childEv'=FALSE /\ childRan'=(childRan \/ (~ABlocked /\ b="succeeded")) /\ UNCHANGED <<phase,msg,passed,b>>
Next == Stall\/Output\/Probe\/BDone\/Main
Spec == Init /\ [][Next]_vars
NotRunningUnlessPassed == phase="running" => passed
ChildWaits == childRan => passed
====
