#!/bin/bash
# usage: run.sh  -- runs every model, writes logs in out/
cd "$(dirname "$0")"; mkdir -p cfg out tmp
r(){ # label module kind property constants...
 local l=$1 m=$2 k=$3 p=$4; shift 4
 { echo "SPECIFICATION Spec"; echo "$k $p"; echo CONSTANTS; printf '  %s\n' "$@"; } > cfg/$l.cfg
 java -XX:-UsePerfData -XX:+UseParallelGC -Djava.io.tmpdir=$PWD/tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -deadlock -metadir tmp/$l -config cfg/$l.cfg $m.tla > out/$l.log 2>&1
 printf '%-24s %-26s %s | %s\n' $l $p "$(grep -m1 -E 'is violated|properties were violated|No error|Error:' out/$l.log)" "$(grep -m1 'distinct states found' out/$l.log)"
}
for F in FALSE TRUE; do
 r HostWait_stop_$F HostWait PROPERTY StopTerminates Fixed=$F
 r HostWait_orph_$F HostWait PROPERTY NoOrphan Fixed=$F
 r Probe_restart_$F Probe PROPERTY Restarts Fixed=$F 'Policy="Always"' Crash=FALSE
 r Probe_backoff_$F Probe PROPERTY Restarts Fixed=$F 'Policy="OnFailure"' Crash=TRUE
 r Probe_report_$F Probe INVARIANT FailureReported Fixed=$F 'Policy="Never"' Crash=FALSE
 r Probe_exit_$F Probe PROPERTY KitExits Fixed=$F 'Policy="Never"' Crash=FALSE
 r Diamond_$F Diamond INVARIANT OneRun Fixed=$F
 r Diamond_live_$F Diamond PROPERTY Runs Fixed=$F
 r Ready_ports_$F Ready INVARIANT ChildAfterReady HasPorts=FALSE MaxProbes=3 ST=1 FT=3 Stall=FALSE FixPorts=$F FixFlap=TRUE FixStall=TRUE
 r Ready_flap_$F Ready INVARIANT ChildOnce HasPorts=TRUE MaxProbes=4 ST=1 FT=3 Stall=FALSE FixPorts=TRUE FixFlap=$F FixStall=TRUE
 r Ready_stall_$F Ready INVARIANT ChildAfterReady HasPorts=TRUE MaxProbes=3 ST=1 FT=3 Stall=TRUE FixPorts=TRUE FixFlap=TRUE FixStall=$F
 r Exit_$F Exit INVARIANT ExitOnlyWhenDone Fixed=$F
 r Sema_exit_$F Sema INVARIANT NoFalseExit Fixed=$F
 r Sema_shutdown_$F Sema INVARIANT NoFalseFailureAtShutdown Fixed=$F
 r Hook_$F Hook INVARIANT HookOutputKept Fixed=$F Writes=2
 r Envfile_$F Envfile INVARIANT OwnEnv Fixed=$F Lines=3 Cap=4
 r Loops_k8s_$F Loops PROPERTY K8sStops Fixed=$F Nodes=4 StreamCap=3
 r Loops_stream_$F Loops PROPERTY StreamServes Fixed=$F Nodes=4 StreamCap=3
 r Loops_watch_$F Loops PROPERTY ChangeSeen Fixed=$F Nodes=4 StreamCap=3
 r Always_$F Always PROPERTY ChildRuns Fixed=$F
done
