#!/bin/bash
cd "$(dirname "$0")"
two() { # A -> C ; args: typA portsA rA lA polA semaA outA poutA typC polC outC editsA editsC
cat <<X
cTasks == {"A","C"}
cParents == [t \in cTasks |-> IF t="C" THEN {"A"} ELSE {}]
cChildren == [t \in cTasks |-> IF t="A" THEN <<"C">> ELSE <<>>]
cTyp == [A |-> "$1", C |-> "$9"]
cPorts == [A |-> $2, C |-> FALSE]
cRProbe == [A |-> $3, C |-> FALSE]
cLProbe == [A |-> $4, C |-> FALSE]
cPolicy == [A |-> "$5", C |-> "${10}"]
cSema == [A |-> $6, C |-> FALSE]
cOut == [A |-> $7, C |-> ${11}]
cPOut == [A |-> $8, C |-> {}]
cEdits == [A |-> ${12}, C |-> ${13}]
X
}
one() { # single task A
cat <<X
cTasks == {"A"}
cParents == [t \in cTasks |-> {}]
cChildren == [t \in cTasks |-> <<>>]
cTyp == [t \in cTasks |-> "$1"]
cPorts == [t \in cTasks |-> $2]
cRProbe == [t \in cTasks |-> $3]
cLProbe == [t \in cTasks |-> $4]
cPolicy == [t \in cTasks |-> "$5"]
cSema == [t \in cTasks |-> $6]
cOut == [t \in cTasks |-> $7]
cPOut == [t \in cTasks |-> $8]
cEdits == [t \in cTasks |-> $9]
X
}
diamond() { # A,B -> C ; typB portsB poutB editsA editsB outB
cat <<X
cTasks == {"A","B","C"}
cParents == [t \in cTasks |-> IF t="C" THEN {"A","B"} ELSE {}]
cChildren == [t \in cTasks |-> IF t="C" THEN <<>> ELSE <<"C">>]
cTyp == [A |-> "Job", B |-> "$1", C |-> "Service"]
cPorts == [A |-> FALSE, B |-> $2, C |-> FALSE]
cRProbe == [t \in cTasks |-> FALSE]
cLProbe == [t \in cTasks |-> FALSE]
cPolicy == [A |-> "Never", B |-> "${7:-Never}", C |-> "Always"]
cSema == [t \in cTasks |-> FALSE]
cOut == [A |-> {"ok"}, B |-> $6, C |-> {}]
cPOut == [A |-> {}, B |-> $3, C |-> {}]
cEdits == [A |-> $4, B |-> $5, C |-> 0]
X
}
F=FALSE; T=TRUE; OK='{"ok"}'; FL='{"fail"}'; N='{}'
g() { ./gen.sh "$@"; }
# E1 per-parent generations. Prompt keeps the state space small: exits happen while the loop is idle
diamond Job $F $N 1 1 $OK | g E1 ChildUpToDate '{"quietEdits"}' 6 6 $T $F '{"C"}' 1
diamond Job $F $N 1 1 $OK | g E1fix ChildUpToDate '{"gens","quietEdits"}' 6 6 $T $F '{"C"}' 1
# E2 self-deadlock: smallest graph with 2 independent jobs (cap 2*2) and one watched job (cap 2)
one Job $F $F $F Never $F "$OK" "$N" 1 | g E2 MainNotStuck "$N" 2 3 $F $F '{"A"}' 1
two Service $F $F $F Always $F "$N" "$N" Service Always "$N" 1 0 | g E2b MainNotStuck "$N" 4 4 $F $F '{"C"}' 1
diamond Job $F $N 0 0 $OK | g E2c MainNotStuck "$N" 6 3 $F $F '{"C"}' 1
# E3 job with Always and a dependant
two Job $F $F $F Always $F "$OK" "$N" Service Always "$N" 0 0 | g E3 NoChildStart "$N" 4 5 $T $F '{"C"}' 1
two Job $F $F $F Always $F "$OK" "$N" Service Always "$N" 0 0 | g E3fix NoChildStart '{"queueFirst"}' 4 5 $T $F '{"C"}' 1
# E4 liveness failure, Always / Never
one Service $F $F $T Always $F "$N" "$FL" 0 | g E4 Restarted "$N" 4 3 $T $F '{"A"}' 1
one Service $F $F $T Always $F "$N" "$FL" 0 | g E4fix Restarted '{"probeRestart"}' 4 3 $T $F '{"A"}' 1
one Service $T $F $F Never $F "$N" "$FL" 0 | g E5 FailureKept "$N" 4 3 $T $F '{"A"}' 1
one Service $T $F $F Never $F "$N" "$FL" 0 | g E5fix FailureKept '{"probeRestart"}' 4 3 $T $F '{"A"}' 1
# E6 semaphore wait cancelled by a re-run (seats held by another workflow task => 0 free)
one Job $F $F $F Never $T "$OK" "$N" 1 | g E6 NoFalseFailure "$N" 4 3 $T $F '{"A"}' 0
one Job $F $F $F Never $T "$OK" "$N" 1 | g E6b NoFalseStop "$N" 4 3 $T $F '{"A"}' 0
one Job $F $F $F Never $T "$OK" "$N" 1 | g E6fix NoFalseStop '{"semCancel"}' 4 3 $T $F '{"A"}' 0
# E7 readiness probe without ports
two Service $F $T $F Always $F "$N" "$OK" Service Always "$N" 0 0 | g E7 ReadyFirst "$N" 4 4 $T $F '{"C"}' 1
two Service $F $T $F Always $F "$N" "$OK" Service Always "$N" 0 0 | g E7b SingleStart "$N" 4 4 $T $F '{"C"}' 1
two Service $F $T $F Always $F "$N" "$OK" Service Always "$N" 0 0 | g E7fix "ReadyFirst SingleStart" '{"readyNoPorts"}' 4 4 $T $F '{"C"}' 1
# E8 service stalled while starting
diamond Service $T "$OK" 0 0 "$N" Always | g E8 ReadyFirst "$N" 6 4 $T $T '{"C"}' 1
diamond Service $T "$OK" 0 0 "$N" Always | g E8fix ReadyFirst '{"stall"}' 6 4 $T $T '{"C"}' 1
# E9 service with OnFailure/Never
one Service $T $F $F OnFailure $F "$N" "$OK" 0 | g E9 ServiceKept "$N" 4 3 $T $F '{"A"}' 1
one Service $T $F $F OnFailure $F "$N" "$OK" 0 | g E9fix ServiceKept '{"svcExit"}' 4 3 $T $F '{"A"}' 1
# E10 late probe callback
one Service $T $F $F Never $F "$OK" "$FL" 0 | g E10 NoLateProbe "$N" 4 3 $F $F '{"A"}' 1
# E11 old run writes succeeded over the re-run
one Job $F $F $F Never $F "$OK" "$N" 1 | g E11 NoLostRerun "$N" 4 3 $F $F '{"A"}' 1
one Job $F $F $F Never $F "$OK" "$N" 1 | g E11fix NoLostRerun '{"stale"}' 4 3 $F $F '{"A"}' 1
# control: plain chain, everything holds
two Job $F $F $F Never $F "$OK" "$N" Job Never "$OK" 0 0 | g CTL "NoFalseFailure NoFalseStop ReadyFirst SingleStart ServiceKept NoLostRerun ChildUpToDate" "$N" 4 3 $F $F '{"C"}' 1
for n in ${ONLY:-E1 E1fix E2 E2b E2c E3 E3fix E4 E4fix E5 E5fix E6 E6b E6fix E7 E7b E7fix E8 E8fix E9 E9fix E10 E11 E11fix CTL}; do ./run.sh $n 60; done
