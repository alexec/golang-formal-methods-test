#!/bin/bash
cd "$(dirname "$0")"
I="INIT Init
NEXT Next"; S="SPECIFICATION Spec"; r=./run.sh
for f in FALSE TRUE; do
 for p in Detects NoFalseAlarm AcceptedCanStart; do $r Cycle_${p}_$f Cycle "$I" "INVARIANT $p" Fixed=$f; done
 $r Diamond_once_$f Diamond "$S" "INVARIANT AtMostOneRun" Fixed=$f
 $r Diamond_live_$f Diamond "$S" "PROPERTY EventuallyRuns" Fixed=$f
 $r Sema_cancel_$f Sema "$S" "INVARIANT NoLeakOnCancel" FixRelease=$f FixAcquire=TRUE Seats=1 HeldByOther=FALSE 'Policy="Never"'
 $r Sema_log_$f Sema "$S" "INVARIANT NoLeakOnLogErr" FixRelease=$f FixAcquire=TRUE Seats=1 HeldByOther=FALSE 'Policy="Never"'
 $r Sema_kill_$f Sema "$S" "INVARIANT WatchDoesNotKill" FixRelease=TRUE FixAcquire=$f Seats=1 HeldByOther=TRUE 'Policy="Never"'
 $r Restart_order_$f Restart "$S" "INVARIANT ChildBeforeRestart" Fixed=$f
 $r Restart_live_$f Restart "$S" "PROPERTY ChildEventuallyRuns" Fixed=$f
 $r Probe_live_$f Probe "$S" "INVARIANT NeverGivesUp" FixLive=$f FixWindow=TRUE FT=2 ProcCanDie=FALSE MaxRuns=3
 $r Probe_window_$f Probe "$S" "INVARIANT NoDeadEndAfterCrash" FixLive=FALSE FixWindow=$f FT=1 ProcCanDie=TRUE MaxRuns=3
 $r Probe_late_$f Probe "$S" "INVARIANT DeadIsNotRunning" FixLive=FALSE FixWindow=$f FT=2 ProcCanDie=TRUE MaxRuns=3
 $r Stall_unstall_$f Stall "$S" "INVARIANT NotRunningBeforeReady" FixUnstall=$f FixBlocked=TRUE 'Policy="Always"'
 $r Stall_blocks_$f Stall "$S" "INVARIANT StalledStartingBlocks" FixUnstall=TRUE FixBlocked=$f 'Policy="Always"'
 $r Stall_exit_$f Stall "$S" "INVARIANT NoExitBeforeReady" FixUnstall=$f FixBlocked=$f 'Policy="Never"'
 $r Queued_$f Queued "$S" "INVARIANT SupersededRunDoesNotComplete" Fixed=$f
done
$r Probe_blip Probe "$S" "INVARIANT ChildrenReleasedOncePerRun" FixLive=FALSE FixWindow=TRUE FT=2 ProcCanDie=FALSE MaxRuns=3
for p in LiveServiceIsNotFinished RunningJobBlocks RunningServiceCompletes; do $r Exit_$p Exit "$I" "INVARIANT $p" Dummy=0; done
for p in IntNotTruncated ProbePortNotClamped StringNotTruncated IntListAccepted NullIsNoPort PrintedPortRight ProbeDialsHostPort RoundTrip; do $r Ports_$p Ports "$I" "INVARIANT $p"; done
