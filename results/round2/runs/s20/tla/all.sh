#!/bin/bash
r=$(dirname "$0")/run.sh
P="FT=3 ST=1 MaxProbes=7"
bash $r probe_code Probe FailedOnlyAfterStreak FT=3 ST=1 MaxProbes=7 ResetOnSuccess=FALSE
bash $r probe_fix Probe "FailedOnlyAfterStreak FailedAfterStreak" FT=3 ST=1 MaxProbes=7 ResetOnSuccess=TRUE
bash $r port_code Port RoundTrip FixOrder=FALSE FixRange=FALSE
bash $r port_int Port IntFaithful FixOrder=TRUE FixRange=FALSE
bash $r port_fix Port "RoundTrip IntFaithful" FixOrder=TRUE FixRange=TRUE
bash $r skip_code Skip SkipSound FixOldest=FALSE FixDir=FALSE UseDir=FALSE
bash $r skip_dir Skip SkipSound FixOldest=TRUE FixDir=FALSE UseDir=TRUE
bash $r skip_fix Skip SkipSound FixOldest=TRUE FixDir=TRUE UseDir=TRUE
s() { bash $r $1 Sched "$2" "Scenario=\"$3\"" "Fixes=$4" "MaxFail=$5"; }
s blocked_code DepsReady jobs '{}' 1
s blocked_fix DepsReady jobs '{"blocked"}' 1
s stall_code DepsReady stall '{"blocked"}' 0
s stall_fix DepsReady stall '{"blocked","stalled"}' 0
s noports_code DepsReady noports '{}' 0
s noports_fix DepsReady noports '{"readiness"}' 0
s onfailure_code Restarted onfailure '{}' 1
s onfailure_fix Restarted onfailure '{"onfailure"}' 1
s probefail_code Restarted probe '{}' 1
s probefail_fix Restarted probe '{"proberestart"}' 1
s logfile_code Restarted logfile '{}' 1
s logfile_fix Restarted logfile '{"logfile"}' 1
s double_code RunOnce jobs '{"blocked"}' 0
s double_fix RunOnce jobs '{"blocked","gen"}' 0
s sanity_jobs CNeverStarts jobs '{"blocked","gen"}' 0
s sanity_stall CNeverStarts stall '{"blocked","stalled"}' 0
s sanity_noports CNeverStarts noports '{"readiness"}' 0
bash $r sema_code Sema NoSpuriousAbort FixSema=FALSE
bash $r sema_fix Sema NoSpuriousAbort FixSema=TRUE
