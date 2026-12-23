#!/bin/sh
# gen.sh NAME TASKS PARENTS CHILDREN TYPE POLICY PORTS READY LIVE SEMA OUTCOMES LOGFAIL REQ MAXRUNS WATCH STALLS INTS FIX INVARIANTS
n=$1
cat > $n.tla <<X
---- MODULE $n ----
EXTENDS Sched
cT == $2
cP == $3
cC == $4
cTy == $5
cPo == $6
cHp == $7
cR == $8
cL == $9
cS == ${10}
cO == ${11}
cLf == ${12}
cRq == ${13}
cW == ${15}
cSt == ${16}
cF == ${18}
====
X
cat > $n.cfg <<X
SPECIFICATION Spec
CHECK_DEADLOCK FALSE
CONSTANTS
 Tasks <- cT
 Parents <- cP
 Children <- cC
 Type <- cTy
 Policy <- cPo
 HasPorts <- cHp
 HasReady <- cR
 HasLive <- cL
 HasSema <- cS
 Outcomes <- cO
 LogFail <- cLf
 Requested <- cRq
 MaxRuns = ${14}
 Watch <- cW
 Stalls <- cSt
 Interrupts = ${17}
 Fix <- cF
INVARIANTS ${19}
X
