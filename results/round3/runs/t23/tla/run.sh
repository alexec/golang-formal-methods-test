#!/bin/bash
# usage: run.sh; writes one cfg + log per check, prints a result line each
cd "$(dirname "$0")"; mkdir -p cfg out tmp
t(){ # name module kind(INVARIANT|PROPERTY) prop constants...
 local n=$1 m=$2 k=$3 p=$4; shift 4
 { echo "SPECIFICATION Spec"; echo "$k $p"; for c in "$@"; do echo "CONSTANT $c"; done; } > cfg/$n.cfg
 java -Djava.io.tmpdir=$PWD/tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -deadlock -metadir tmp/$n -config cfg/$n.cfg $m > out/$n.log 2>&1
 printf '%-28s exit=%-3s %s\n' $n $? "$(grep -E 'No error has|is violated|violated by|were violated|rror:' out/$n.log | head -2 | tr '\n' ' ')"
}
I=INVARIANT; P=PROPERTY; F=FALSE; T=TRUE
t life_probe Lifecycle $I NeverDead 'ProbeIn={"proc"}' FailIsRestart=$F
t life_restartwin Lifecycle $I NeverDead 'ProbeIn={"restart"}' FailIsRestart=$F
t life_sema Lifecycle $I QueuedNotFailed 'ProbeIn={"sema"}' FailIsRestart=$F
t life_ok Lifecycle $I NeverDead 'ProbeIn={"proc"}' FailIsRestart=$T
t live_report LivenessNever $I ReportsFailure KeepFailed=$F
t live_hang LivenessNever $I NoHang KeepFailed=$F
t live_report_ok LivenessNever $I ReportsFailure KeepFailed=$T
t live_hang_ok LivenessNever $I NoHang KeepFailed=$T
for s in Hook Exit0 NoPorts Flap Stall; do j='Jobs={"A","B"}'; [ $s = Hook ] || j='Jobs={"B"}'
 q=StartedOnce; case $s in NoPorts|Stall) q=NotEarly;; esac
 t disp_$s Dispatch $I $q "Script<-S_$s" "$j"; t disp_${s}_ok Dispatch $I $q "Script<-S_${s}Fixed" "$j"; done
t disp_NoPorts_twice Dispatch $I StartedOnce 'Script<-S_NoPorts' 'Jobs={}'
t always_starve AlwaysJob $P ChildStarts ChildrenFirst=$F
t always_ok AlwaysJob $P ChildStarts ChildrenFirst=$T
t sema_watch SemaCancel $I NoSpuriousExit 'Cause="watch"' Fixed=$F
t sema_stop SemaCancel $I NoFalseFailure 'Cause="stop"' Fixed=$F
t sema_watch_ok SemaCancel $I NoSpuriousExit 'Cause="watch"' Fixed=$T
t sema_stop_ok SemaCancel $I NoFalseFailure 'Cause="stop"' Fixed=$T
t host_grace HostStop $I GraceGiven CtxKills=$T KillGroup=$F
t host_survivor HostStop $I NoSurvivor CtxKills=$F KillGroup=$F
t host_grace_ok HostStop $I GraceGiven CtxKills=$F KillGroup=$T
t host_survivor_ok HostStop $I NoSurvivor CtxKills=$F KillGroup=$T
t ctr_stop ContainerStop $I OldRunDoesNotStopNew Fixed=$F
t ctr_stop_ok ContainerStop $I OldRunDoesNotStopNew Fixed=$T
for k in k8s http sse; do for f in $F $T; do t wait_${k}_fixed$f Waits $P Ends "Kind=\"$k\"" Fixed=$f Nodes=101 Cap=100; done; done
t sse_100_nodes Waits $P Ends 'Kind="sse"' Fixed=$F Nodes=100 Cap=100
t stale_probe StaleProbe $I RunningIsReal Fixed=$F
t stale_probe_ok StaleProbe $I RunningIsReal Fixed=$T
t skip_dir Skip $I NoStaleSkip Fixed=$F
t skip_dir_ok Skip $I NoStaleSkip Fixed=$T
t done_service Completion $I NoLiveServiceKilled Fixed=$F
t done_service_ok Completion $I NoLiveServiceKilled Fixed=$T
t done_stalled Completion $I StalledStartIsNotReady Fixed=$F
t done_skipped Completion $I SkippedExits Fixed=$F
for q in EnvChangeSeen ArgsChangeSeen RoundTrip NoEmptyArg PortKept PrintedPortReal PeriodKept IfNotPresentHonoured; do t cfg_$q Config $I $q; done
