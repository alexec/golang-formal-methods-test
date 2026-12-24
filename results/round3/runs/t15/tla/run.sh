#!/bin/bash
# usage: run.sh ; checks each property with Fix=FALSE (code) and Fix=TRUE (control)
cd "$(dirname "$0")"; export TMPDIR=$PWD/../tmp; mkdir -p cfg out "$TMPDIR"; : > SUMMARY.txt
c(){ # module property kind extra-constants
 for f in FALSE TRUE; do n="$1-$2${5:+-$5}-$f"
  { echo "SPECIFICATION Spec"; echo "CONSTANT Fix = $f"; [ -n "$4" ] && printf "CONSTANT %s\n" "$4" | tr ';' '\n'; echo "$3 $2"; } > cfg/$n.cfg
  java -Djava.io.tmpdir=$TMPDIR -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -deadlock -metadir $TMPDIR/$n -config cfg/$n.cfg $1.tla > out/$n.txt 2>&1
  r=$(grep -m1 -E "is violated|were violated|No error has been found|^Error:" out/$n.txt); s=$(grep -E "distinct states found" out/$n.txt|tail -1|sed 's/, 0 states.*//')
  echo "$n | $r | $s" | tee -a SUMMARY.txt; done; }
I=INVARIANT; P=PROPERTY
c Dispatch OneRun $I; c Dispatch Runs $P
c Outcome Handled $P 'Cause = "probe";Policy = "Never"' probeNever
c Outcome Handled $P 'Cause = "probe";Policy = "Always"' probeAlways
c Outcome HookRuns $P 'Cause = "probe";Policy = "Never"' probeNever
c Outcome Handled $P 'Cause = "log";Policy = "Always"' logAlways
c Outcome HookRuns $P 'Cause = "log";Policy = "Never"' logNever
c Outcome Handled $P 'Cause = "exit";Policy = "Always"' exitAlways
c Ready ReleasedOnlyWhenUp $I 'HasPorts = FALSE;MaxProbes = 5' noPorts
c Ready ReleasedOnce $I 'HasPorts = TRUE;MaxProbes = 5' ports
c StaleProbe RunningMeansReady $I
for p in NotEarly NotMissed ChildAfterReady; do c Stall $p $I 'T = 3;Max = 8'; done
c Debounce SourceReruns $P; c AlwaysJob ChildRuns $P; c StartingDrop Fresh $I
c SemaCancel NoFalseFailure $I
c HostStop GraceHonoured $I 'G = 3'; c HostStop NoOrphans $I 'G = 3'
c ContainerRestart Safe $I; c K8sDelete ShutdownEnds $P; c K8sTail OneTail $I
c Events Connects $P 'N = 4;Cap = 3' N4cap3; c Events Consistent $I 'N = 2;Cap = 3' N2cap3
c LogTail AllOutputShown $I; c EarlyExit NoStaleSuccess $I; c WatchErr Delivered $P
for p in RunningJobBlocks ServiceIsService PortKept PrintedPort SkipOnlyIfUpToDate ReusedContainerHasCurrentEnv NoEmptyArgs AllLogged; do c Config $p $I; done
