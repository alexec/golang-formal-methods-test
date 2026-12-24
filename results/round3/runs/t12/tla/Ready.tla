---- MODULE Ready ----
\* Service P -> child C, C also has a job parent J. probeLoop (probe.go:45-57), readyFunc,
\* run.go:494-500, markStalled, phase.Blocked. Child starts are counted per service run.
EXTENDS Naturals
CONSTANTS HasPorts, MaxProbes, ST, FT, Stall, FixPorts, FixFlap, FixStall
VARIABLES phase, up, s, f, n, gen, last, runs, begun, everReady, bad, jdone, wasStarting
vars == <<phase,up,s,f,n,gen,last,runs,begun,everReady,bad,jdone,wasStarting>>
Init == /\ phase="waiting" /\ up=FALSE /\ s=0 /\ f=0 /\ n=0 /\ gen=0 /\ last=0 /\ runs=0
        /\ begun=FALSE /\ everReady=FALSE /\ bad=FALSE /\ jdone=FALSE /\ wasStarting=FALSE
\* child event handled by main; job parent J must be done and P not blocking
Kick(ph,g,j,er) == LET blocked == ~j \/ ~(ph="running" \/ (ph="stalled" /\ ~(FixStall /\ wasStarting)))
                IN IF ~blocked /\ (runs=0 \/ g>last)
                   THEN runs'=runs+1 /\ last'=g /\ bad'=(bad \/ ~er)
                   ELSE UNCHANGED <<runs,last,bad>>
Begin == /\ phase="waiting" /\ begun'=TRUE /\ UNCHANGED <<up,s,f,n,jdone,wasStarting,everReady>>
         /\ IF HasPorts \/ FixPorts THEN phase'="starting" /\ UNCHANGED <<gen,last,runs,bad>>
            ELSE phase'="running" /\ gen'=gen+1 /\ Kick("running",gen+1,jdone,everReady)
JobDone == /\ ~jdone /\ jdone'=TRUE /\ Kick(phase,gen,TRUE,everReady) /\ UNCHANGED <<phase,up,s,f,n,gen,begun,everReady,wasStarting>>
MarkStalled == /\ Stall /\ phase \in {"starting","running"} /\ wasStarting'=(phase="starting") /\ phase'="stalled"
               /\ UNCHANGED <<up,s,f,n,gen,last,runs,begun,everReady,bad,jdone>>
Probe(ok) == /\ begun /\ n<MaxProbes /\ phase # "failed" /\ n'=n+1
             /\ s'=(IF ok THEN s+1 ELSE 0) /\ f'=(IF ok THEN 0 ELSE f+1)
             /\ UNCHANGED <<up,begun,jdone,wasStarting>>
             /\ IF s'=ST /\ ~(FixFlap /\ everReady)
                THEN /\ phase'="running" /\ everReady'=TRUE /\ gen'=gen+1 /\ Kick("running",gen+1,jdone,TRUE)
                ELSE /\ phase'=(IF s'#ST /\ f'=FT THEN "failed" ELSE phase)
                     /\ UNCHANGED <<everReady,gen,last,runs,bad>>
Next == Begin \/ JobDone \/ MarkStalled \/ Probe(TRUE) \/ Probe(FALSE) \/ UNCHANGED vars
Spec == Init /\ [][Next]_vars
ChildAfterReady == ~bad
ChildOnce == runs <= 1
====
