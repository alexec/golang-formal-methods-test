#!/bin/bash
# name | module | invariants | properties | constants (;-separated)
cd "$(dirname "$0")"; mkdir -p cfg out
while IFS='|' read -r n m i p c; do
 [ -z "$n" ] && continue
 { echo "SPECIFICATION Spec"; echo "CHECK_DEADLOCK FALSE"; for x in $i; do echo "INVARIANT $x"; done
   for x in $p; do echo "PROPERTY $x"; done; [ -n "$c" ] && echo "CONSTANTS" && tr ';' '\n' <<<"$c"; } > cfg/$n.cfg
 java -Djava.io.tmpdir="$PWD/out" -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -metadir "$PWD/out/meta-$n" -config cfg/$n.cfg $m.tla > out/$n.txt 2>&1
 echo "$n: $(grep -hE 'No error has|(is|were) violated|^Error' out/$n.txt | head -1 | tr '\n' ' ') $(grep 'distinct states found' out/$n.txt | tail -1)"
done <<'T'
sup_newest|Supersede|OnlyNewest||N=3;Fixed=FALSE;Fifo=TRUE
sup_live|Supersede||NewestRuns|N=3;Fixed=FALSE;Fifo=TRUE
sup_order|Supersede||NoInversion|N=3;Fixed=FALSE;Fifo=FALSE
sup_fixed|Supersede|OnlyNewest|NewestRuns NoInversion|N=4;Fixed=TRUE;Fifo=FALSE
slot_cancel|Slot|SlotReturned||N=2;Seats=1;AllowCancel=TRUE;AllowLogFail=FALSE;FixRelease=FALSE;FixAcquire=TRUE
slot_cancel_live|Slot||LastRunEnds|N=2;Seats=1;AllowCancel=TRUE;AllowLogFail=FALSE;FixRelease=FALSE;FixAcquire=TRUE
slot_log|Slot|SlotReturned||N=2;Seats=1;AllowCancel=FALSE;AllowLogFail=TRUE;FixRelease=FALSE;FixAcquire=TRUE
slot_acqfail|Slot|RerunNoExit||N=2;Seats=1;AllowCancel=TRUE;AllowLogFail=FALSE;FixRelease=TRUE;FixAcquire=FALSE
slot_fixed|Slot|SlotReturned RerunNoExit|LastRunEnds|N=3;Seats=1;AllowCancel=TRUE;AllowLogFail=FALSE;FixRelease=TRUE;FixAcquire=TRUE
slot_fixed_log|Slot|SlotReturned||N=3;Seats=1;AllowCancel=TRUE;AllowLogFail=TRUE;FixRelease=TRUE;FixAcquire=TRUE
cycle|Cycle|Refused||Node={a,b,c};Fixed=FALSE
cycle_hang|Cycle|CanStart||Node={a,b,c};Fixed=FALSE
cycle_noalarm|Cycle|NoFalseAlarm||Node={a,b,c};Fixed=FALSE
cycle_fixed|Cycle|Refused NoFalseAlarm CanStart||Node={a,b,c};Fixed=TRUE
ready_output|Ready|NotRunningUnlessPassed||HasPorts=TRUE;FixUnstall=FALSE;FixStalled=TRUE;FixNoPorts=TRUE;AllowOutput=TRUE
ready_output_child|Ready|ChildWaits||HasPorts=TRUE;FixUnstall=FALSE;FixStalled=TRUE;FixNoPorts=TRUE;AllowOutput=TRUE
ready_quiet_child|Ready|ChildWaits||HasPorts=TRUE;FixUnstall=TRUE;FixStalled=FALSE;FixNoPorts=TRUE;AllowOutput=FALSE
ready_noports|Ready|ChildWaits||HasPorts=FALSE;FixUnstall=TRUE;FixStalled=TRUE;FixNoPorts=FALSE;AllowOutput=FALSE
ready_fixed|Ready|NotRunningUnlessPassed ChildWaits||HasPorts=TRUE;FixUnstall=TRUE;FixStalled=TRUE;FixNoPorts=TRUE;AllowOutput=TRUE
ready_fixed_noports|Ready|NotRunningUnlessPassed ChildWaits||HasPorts=FALSE;FixUnstall=TRUE;FixStalled=TRUE;FixNoPorts=TRUE;AllowOutput=TRUE
stale|StaleProbe|NewRunReady||Fixed=FALSE
stale_fixed|StaleProbe|NewRunReady||Fixed=TRUE
gen|Gen|Once||Fixed=FALSE
gen_fixed|Gen|Once|Eventually|Fixed=TRUE
live|Live||Restarts|Fixed=FALSE
live_fixed|Live||Restarts|Fixed=TRUE
ports_probe|Ports|ProbeOnHostPort||Fixed=FALSE
ports_log|Ports|LogsHostPort||Fixed=FALSE
ports_int|Ports|IntInRange||Fixed=FALSE
ports_url|Ports|UrlInRange||Fixed=FALSE
ports_string|Ports|StringInRange||Fixed=FALSE
ports_fixed|Ports|ProbeOnHostPort LogsHostPort IntInRange UrlInRange StringInRange||Fixed=TRUE
T
rm -rf out/meta-*
