------------------------------- MODULE Debounce -------------------------------
\* run.go:153-186. One timer, 100ms = 2 ticks. Source and target are both in a watched directory.
EXTENDS Naturals
CONSTANT Fix
VARIABLES now, src, tgt, timer, what, reruns
vars == <<now,src,tgt,timer,what,reruns>>
Init == now=0 /\ src=FALSE /\ tgt=FALSE /\ timer=0 /\ what="none" /\ reruns=0
Src == ~src /\ src'=TRUE /\ timer'=2 /\ what'="src" /\ UNCHANGED <<now,tgt,reruns>>
Tgt == ~tgt /\ tgt'=TRUE /\ (IF Fix THEN UNCHANGED <<timer,what>> ELSE timer'=2 /\ what'="tgt") /\ UNCHANGED <<now,src,reruns>>
Tick == timer>0 /\ timer'=timer-1 /\ now'=now+1
        /\ reruns'=(IF timer=1 /\ what="src" THEN reruns+1 ELSE reruns) /\ UNCHANGED <<src,tgt,what>>
Next == Src\/Tgt\/Tick
Spec == Init /\ [][Next]_vars /\ WF_vars(Tick)
SourceReruns == src ~> (reruns>0)
=============================================================================
