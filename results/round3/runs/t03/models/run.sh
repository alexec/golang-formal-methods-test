#!/bin/bash
# usage: run.sh ; writes out/<name>.txt and a summary. All files stay below this directory.
cd "$(dirname "$0")"; mkdir -p out cfg meta ../tmp; : > summary.txt
r(){ # name module kind(INVARIANT|PROPERTY) prop constants...
 local n=$1 m=$2 k=$3 p=$4; shift 4
 { echo "SPECIFICATION Spec"; echo "CHECK_DEADLOCK FALSE"; echo "$k $p"; echo CONSTANTS; printf ' %s\n' "$@"; } > cfg/$n.cfg
 java -Djava.io.tmpdir="$PWD/../tmp" -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 2 -metadir meta/$n -config cfg/$n.cfg $m.tla > out/$n.txt 2>&1
 local rc=$?; local res; if grep -q "No error has been found" out/$n.txt; then res=PASS
 elif grep -qE "is violated|properties were violated" out/$n.txt; then res=VIOLATED; else res=ERROR; fi
 echo "$n rc=$rc $res $(grep -E 'distinct states found' out/$n.txt | tail -1)" | tee -a summary.txt; }
b(){ local m=$1 k=$2 p=$3; shift 3; r $m-$p-code $m $k $p 'Fix=FALSE' "$@"; r $m-$p-fix $m $k $p 'Fix=TRUE' "$@"; }
b ProbeFail INVARIANT NeverReportsFailure
b ProbeFail PROPERTY AlwaysRestarts
b SemaWait INVARIANT EditDoesNotKillGraph
b SemaWait INVARIANT InterruptIsNotFailure
b Watch PROPERTY EditsArePickedUp
b Diamond INVARIANT ChildRunsOnce
b Restart INVARIANT OnFailureDoesNotRerunSuccess
b Stalled INVARIANT ChildNeedsReady 'Policy="Always"'
b Stalled INVARIANT ExitNeedsReady 'Policy="Never"'
r Stalled-ExitNeedsProcessEnd-code Stalled INVARIANT ExitNeedsProcessEnd 'Fix=TRUE' 'Policy="Never"'
b Readiness INVARIANT ChildNeedsReady 'HasPorts=FALSE'
b Readiness INVARIANT BlipDoesNotRestartChildren 'HasPorts=TRUE'
b AfterExit INVARIANT ExitZeroStaysSucceeded 'Kind="liveness"'
b AfterExit PROPERTY CrashRestarts 'Kind="readiness"'
b StaleRun INVARIANT OneStartPerLatestRun
b HostStop INVARIANT GraceHonoured 'DescHoldsPipe=TRUE'
b HostStop INVARIANT NoOverlap 'DescHoldsPipe=FALSE'
b HostStop INVARIANT NoOrphan 'DescHoldsPipe=FALSE'
b ContainerStop INVARIANT OldRunDoesNotKillNew
b K8sDelete PROPERTY ShutdownEnds
b K8sOnce INVARIANT OneActive
b WatcherErr PROPERTY EditsSeen
for c in Legacy PortNum Banner ProbePort Period SkipOK HashOK SplitOK; do r Config-$c Config INVARIANT OK "Check=\"$c\""; done
