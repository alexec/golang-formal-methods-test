#!/bin/bash
cd "$(dirname "$0")"; I=INVARIANT
for f in FALSE TRUE; do F=Fixed=$f
r(){ n=$1; shift; ./run.sh ${n}_$f "$@"; }
r gen_alive ServiceGen $I ChildAlive $F MaxCrash=2
r gen_rerun ServiceGen $I ChildRerun $F MaxCrash=1
r probe_restart ProbeRun $I Restarted $F 'Policy="Always"' 'Cause="hung"'
r probe_window ProbeRun $I Restarted $F 'Policy="Always"' 'Cause="crash"'
r probe_report ProbeRun $I Reported $F 'Policy="Never"' 'Cause="hung"'
r probe_idle ProbeRun $I NoIdle $F 'Policy="Never"' 'Cause="hung"'
[ $f = FALSE ] && r probe_wait ProbeRun $I WindowSafe $F 'Policy="Always"' 'Cause="crash"'
r stale StaleProbe $I RunningIsReady $F
r sema_kill Sema $I OnlyUserStops $F
r sema_int Sema $I CleanInterrupt $F
r debounce Debounce $I AllRun $F
r gate_stall Gate $I ChildAfterReady $F HasPorts=TRUE CanStall=TRUE
r gate_done Gate $I CompleteAfterReady $F HasPorts=TRUE CanStall=TRUE
r gate_noports Gate $I ChildAfterReady $F HasPorts=FALSE CanStall=FALSE
r always AlwaysJob $I ChildStarts $F
r host_grace HostStop $I GraceGiven $F
r host_orphan HostStop $I NoOrphan $F
r contstop ContStop $I Run2Safe $F
r k8sdel K8sDelete PROPERTY Stops $F
r podonce PodOnce $I OneTail $F
r sse101 Blocking PROPERTY Progress $F 'Kind="sse"' N=101
r watcherr Blocking PROPERTY Progress $F 'Kind="watcherr"' N=1
r http Blocking PROPERTY Progress $F 'Kind="http"' N=1
done
./run.sh sse100 Blocking PROPERTY Progress Fixed=FALSE 'Kind="sse"' N=100
for p in PortRange TypeCase PeriodKept ProbeUsable SkipSound WordsNoEmpty WordsAll NullNoop SkippedIsDone ReuseSound LogWritable PrintedPort; do ./run.sh cfg_$p Config $I $p; done
