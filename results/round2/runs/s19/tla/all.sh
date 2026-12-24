#!/bin/bash
cd "$(dirname "$0")"
T=TRUE F=FALSE
P="OnlyAfterConsecutive"
./run.sh probe_bug Probe "$P" "" F=3 S=1 MaxLen=8 FixReset=$F
./run.sh probe_fix Probe "$P DeclaredWhenDue" "" F=3 S=1 MaxLen=8 FixReset=$T
./run.sh port_bug Port RoundTrip "" P=4 FixOrder=$F FixRange=$T FixDisplay=$T
./run.sh portint_bug Port IntParse "" P=4 FixOrder=$T FixRange=$F FixDisplay=$T
./run.sh porturl_bug Port UrlOK "" P=4 FixOrder=$T FixRange=$T FixDisplay=$F
./run.sh port_fix Port "RoundTrip IntParse UrlOK" "" P=4 FixOrder=$T FixRange=$T FixDisplay=$T
./run.sh skip_bug Skip SkipSound "" T=4 UseDir=$F FixMin=$F FixDir=$T
./run.sh skipdir_bug Skip SkipSound "" T=4 UseDir=$T FixMin=$T FixDir=$F
./run.sh skip_fix Skip "SkipSound SkipComplete" "" T=4 UseDir=$F FixMin=$T FixDir=$T
./run.sh skipdir_fix Skip "SkipSound SkipComplete" "" T=4 UseDir=$T FixMin=$T FixDir=$T
d() { n=$1 k=$2 w=$3 s=$4; shift 4; ./run.sh $n Deps "$INV" "" "Kind<-$k" MaxWatch=$w CanStall=$s FixLoop=$1 FixStall=$2 FixNoPorts=$3 FixStale=$4; }
INV=DepsReady
d deps_loop_bug KJobJob 0 $F $F $T $T $T
d deps_stall_bug KSvcJob 0 $T $T $F $T $T
d deps_noports_bug KNoPorts 0 $F $T $T $F $T
d deps_stale_bug KSvcJob 1 $F $T $T $T $F
for k in KJobJob KSvcJob KNoPorts KPlain; do d deps_fix_$k $k 2 $T $T $T $T $T; done
INV=ChildNeverStarts
d deps_reach KSvcJob 1 $T $T $T $T $T
r() { n=$1; shift; ./run.sh $n Restart "" RestartedAfterFailure Policy=\"$1\" HasProbe=$2 LogMayFail=$3 ProcMayFail=$4 MaxRuns=3 FixPolicy=$5 FixProbe=$6 FixLog=$7; }
r restart_policy_bug OnFailure $F $F $T $F $T $T
r restart_probe_bug Always $T $F $F $T $F $T
r restart_probe_delay_bug Always $T $F $T $T $F $T
r restart_log_bug Always $F $T $F $T $T $F
r restart_always_ok Always $F $F $T $F $F $F
r restart_fix_always Always $T $T $T $T $T $T
r restart_fix_onfailure OnFailure $T $T $T $T $T $T
./run.sh sema_bug Sema NoSpuriousExit "" FixSema=$F
./run.sh sema_fix Sema NoSpuriousExit "" FixSema=$T
