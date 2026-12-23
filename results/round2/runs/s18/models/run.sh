#!/bin/bash
# usage: run.sh ; writes cfgs and logs next to the models
cd "$(dirname "$0")"; mkdir -p out tmp
t(){ # name module "constants" "invariants" ["properties"] [init/next]
 local c=out/$1.cfg
 { [ "$2" = Ports ] && printf 'INIT Init\nNEXT Next\n' || echo "SPECIFICATION Spec"
   [ -n "$3" ] && printf 'CONSTANTS %s\n' "$3"
   [ -n "$4" ] && echo "INVARIANTS $4"; [ -n "$5" ] && echo "PROPERTIES $5"; } > $c
 java -Djava.io.tmpdir=$PWD/tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir tmp/$1 -config $c $2.tla > out/$1.log 2>&1
 echo "$1: exit=$? $(grep -E 'is violated|were violated|No error has|^Error: [^TI]|distinct states found' out/$1.log | tr '\n' ' ')"
}
T=TRUE F=FALSE
t sup_bug Supersede "N=3 Fixed=$F" OnlyNewest
t sup_bug3 Supersede "N=3 Fixed=$F" Queued
t sup_fix Supersede "N=4 Fixed=$T" OnlyNewest
B="Runs={r1,r2,r3} Seats=1"
t sem_cancel Sema "$B FixCancel=$F FixLog=$T AllowCancel=$T AllowLogFail=$T" SlotsReturned
t sem_log Sema "$B FixCancel=$T FixLog=$F AllowCancel=$T AllowLogFail=$T" SlotsReturned
t sem_starve Sema "$B FixCancel=$F FixLog=$T AllowCancel=$T AllowLogFail=$F" "" NoStarvation
t sem_fix Sema "$B FixCancel=$T FixLog=$T AllowCancel=$T AllowLogFail=$T" SlotsReturned NoStarvation
t cyc_bug Cycle "Nodes={a,b,c} Fixed=$F" "Refused"
t cyc_noalarm Cycle "Nodes={a,b,c} Fixed=$F" "NoFalseAlarm"
t cyc_fix Cycle "Nodes={a,b,c} Fixed=$T" "Refused NoFalseAlarm"
t port_probe Ports "FixProbe=$F FixRange=$T FixLog=$T" ProbesHostPort
t port_wrap Ports "FixProbe=$T FixRange=$F FixLog=$T" NoWrap
t port_log Ports "FixProbe=$T FixRange=$T FixLog=$F" LogsHostPort
t port_fix Ports "FixProbe=$T FixRange=$T FixLog=$T" "ProbesHostPort NoWrap LogsHostPort"
t stall_output Stall "FixUnstall=$F FixStalled=$T" OutputNotReady
t stall_quiet Stall "FixUnstall=$T FixStalled=$F" QuietNotReady
t stall_fix Stall "FixUnstall=$T FixStalled=$T" "OutputNotReady QuietNotReady"
t disp_bug Dispatch "Fixed=$F" RunsOnce
t disp_fix Dispatch "Fixed=$T" "RunsOnce Reached"
t acq_bug AcquireCancel "Fixed=$F" NotAborted
t acq_fix AcquireCancel "Fixed=$T" NotAborted
t stale_bug StaleProbe "Fixed=$F" ReadyMeansPassed
t stale_fix StaleProbe "Fixed=$T" ReadyMeansPassed
t pf_bug ProbeFail "Fixed=$F" "" Restarted
t pf_fix ProbeFail "Fixed=$T" "" Restarted
t blip_bug Blip "Fixed=$F" ChildrenQueuedOnce
t blip_fix Blip "Fixed=$T" ChildrenQueuedOnce
rm -rf tmp
