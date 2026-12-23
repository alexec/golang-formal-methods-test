#!/bin/bash
# Runs every configuration. Usage: ./run.sh ; output in out/<name>.txt
cd "$(dirname "$0")"; mkdir -p out cfg
t() { # name module kind(INVARIANT|PROPERTY) prop constants...
  n=$1 m=$2 k=$3 p=$4; shift 4
  { echo "SPECIFICATION Spec"; echo "$k $p"; echo CONSTANTS; printf '  %s\n' "$@"; } > cfg/$n.cfg
  case $m in Ports|Skip) sed -i 's/^SPECIFICATION Spec/INIT Init\nNEXT Next/' cfg/$n.cfg;; esac
  java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir states/$n -config cfg/$n.cfg $m.tla > out/$n.txt 2>&1
  printf '%-28s %-26s %s\n' "$n" "$p" "$(grep -E 'No error has been found|is violated|properties were violated|^Error' out/$n.txt | head -1) $(grep 'distinct states found' out/$n.txt | tail -1)"
}
D() { n=$1 p=$2 k=$3 st=$4 b=$5 g=$6 s=$7 np=$8; t $n Dispatch INVARIANT $p "KindA = \"$k\"" AllowStall=$st FixBlocked=$b FixGen=$g FixStall=$s FixNoPorts=$np; }
T=TRUE F=FALSE
D d1_lastparent NoEarlyStart job $F $F $T $T $T
D d1_fixed NoEarlyStart job $F $T $T $T $T
D d2_genrace NoDuplicate job $F $T $F $T $T
D d2_fixed NoDuplicate job $F $T $T $T $T
D d3_stalled NoEarlyStart svcPorts $T $T $T $F $T
D d3_fixed NoEarlyStart svcPorts $T $T $T $T $T
D d4_probeonly NoEarlyStart svcProbeOnly $F $T $T $T $F
D d4_probeonly_dup NoDuplicate svcProbeOnly $F $T $T $T $F
D d4_fixed NoEarlyStart svcProbeOnly $F $T $T $T $T
D d4_fixed_dup NoDuplicate svcProbeOnly $F $T $T $T $T
L() { n=$1 k=$2 p=$3 pol=$4 svc=$5 sem=$6 env=$7 fp=$8 fs=$9; t $n Lifecycle $k $p "Policy = \"$pol\"" Service=$svc Sem=$sem "Env = $env" FixProbe=$fp FixSem=$fs FixOnFailure=${10} FixSvcNever=${11}; }
L l1_onfailure PROPERTY RestartsAfterFailure OnFailure $F $F '{"exitfail"}' $F $F $F $T
L l1_fixed PROPERTY RestartsAfterFailure OnFailure $F $F '{"exitfail"}' $F $F $T $T
L l2_probe_always PROPERTY RestartsAfterFailure Always $T $F '{"probe"}' $F $F $F $T
L l2_fixed PROPERTY RestartsAfterFailure Always $T $F '{"probe","exitfail"}' $T $F $F $T
L l2_crash_then_probe PROPERTY RestartsAfterFailure Always $T $F '{"exitfail","probe"}' $F $F $F $T
L l2_never_hang PROPERTY ProbeFailExits Never $T $F '{"probe"}' $F $F $F $T
L l2_never_result INVARIANT ProbeFailReported Never $T $F '{"probe"}' $F $F $F $T
L l2_never_fixed INVARIANT ProbeFailReported Never $T $F '{"probe"}' $T $F $F $T
L l2_never_fixed2 PROPERTY ProbeFailExits Never $T $F '{"probe"}' $T $F $F $T
L l3_sem_intr INVARIANT NoFalseFailure Never $F $T '{"intr"}' $F $F $F $T
L l3_sem_watch INVARIANT NoSpuriousExit Never $F $T '{"watch"}' $F $F $F $T
L l3_fixed_intr INVARIANT NoFalseFailure Never $F $T '{"intr","watch"}' $F $T $F $T
L l3_fixed_watch INVARIANT NoSpuriousExit Never $F $T '{"intr","watch"}' $F $T $F $T
L l4_svc_never INVARIANT ServiceNotKilledWhenReady Never $T $F '{}' $F $F $F $F
L l4_fixed INVARIANT ServiceNotKilledWhenReady Never $T $F '{}' $F $F $F $T
t r1_order RestartOrder INVARIANT ChildNotDropped FixOrder=$F
t r1_order2 RestartOrder INVARIANT ChildBeforeRestart FixOrder=$F
t r1_fixed RestartOrder INVARIANT ChildNotDropped FixOrder=$T
t r1_fixed2 RestartOrder INVARIANT ChildBeforeRestart FixOrder=$T
t p1_consecutive Probe INVARIANT FailOnlyConsecutive ST=1 FT=3 MaxSteps=8 FixReset=$F
t p1_fixed Probe INVARIANT FailOnlyConsecutive ST=1 FT=3 MaxSteps=8 FixReset=$T
t p2_flap Probe INVARIANT ReadyOncePerRun ST=1 FT=3 MaxSteps=8 FixReset=$T
t p3_stale StaleProbe INVARIANT RunningMeansReady FixCheck=$F
t p3_fixed StaleProbe INVARIANT RunningMeansReady FixCheck=$T
for q in RoundTrip IntRejectsOutOfRange ProbeRejectsOutOfRange PrintedPortIsHostPort; do
  t port_$q Ports INVARIANT $q Fix=$F; t port_${q}_fixed Ports INVARIANT $q Fix=$T; done
t skip Skip INVARIANT SkipOnlyIfAllNewer Fix=$F
t skip_fixed Skip INVARIANT SkipOnlyIfAllNewer Fix=$T
