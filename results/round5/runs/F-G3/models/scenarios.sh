#!/bin/bash
cd "$(dirname "$0")"
D='exitb[0]=1;exitb[1]=1;exitb[2]=1;par[2*N+0]=1;par[2*N+1]=1;'
S='job[0]=0;svc[0]=1;ports[0]=1;'
K='par[1*N+0]=1;exitb[1]=1;'
C="$D" ./run.sh base3fix engine.pml -DN=3 -DR=2 -DFIXGEN -DP_ORDER -DP_ONCE -DP_RESULT -DP_COMPLETE
C="$S policy[0]=Always;lprobe[0]=1;lfail[0]=1;" ./run.sh live_always engine.pml -DN=1
C="$S policy[0]=Never;lprobe[0]=1;lfail[0]=1;" ./run.sh live_never engine.pml -DN=1 -DP_RESULT
C="$S policy[0]=Always;rfail[0]=1;" ./run.sh ready_always engine.pml -DN=1
C="job[0]=0;svc[0]=1;rprobe[0]=1;policy[0]=Always;$K" ./run.sh noports engine.pml -DP_ORDER
C="$S policy[0]=Always;flap[0]=1;$K policy[1]=OnFailure;req[0]=1;" ./run.sh flap engine.pml -DP_ONCE
C="policy[0]=Always;exitb[0]=1;$K" ./run.sh always_child engine.pml -DP_STARVE
C="$S policy[0]=Always;stall[0]=1;exitb[1]=1;exitb[2]=1;par[2*N+0]=1;par[2*N+1]=1;" ./run.sh stall_ready engine.pml -DN=3 -DP_ORDER
C="sem[0]=1;sem[1]=1;exitb[0]=1;exitb[1]=1;intr=1;" ./run.sh sema_intr engine.pml -DP_RESULT
C="job[0]=0;exitb[0]=1;exitb[1]=1;exitb[2]=1;par[2*N+0]=1;par[2*N+1]=1;" ./run.sh lowercase engine.pml -DN=3 -DP_ORDER
C="targ[0]=1;policy[0]=OnFailure;failb[0]=1;exitb[0]=1;$K" ./run.sh partial_target engine.pml -DP_ORDER
C="$S policy[0]=Always;watchb[0]=1;" ./run.sh lost_start engine.pml -DN=1 -DP_LOST
C="$S policy[0]=Never;failb[0]=1;" ./run.sh stale_ready engine.pml -DN=1 -DSTALEPROBE -DP_STALE
C="$S policy[0]=Never;failb[0]=1;" ./run.sh stale_result engine.pml -DN=1 -DSTALEPROBE -DP_RESULT
C="$S policy[0]=OnFailure;" ./run.sh svc_onfailure engine.pml -DN=1 -DP_KEEP
C="$S policy[0]=Always;logbad[0]=1;" ./run.sh badlog engine.pml -DN=1
C="exitb[0]=2;watchb[0]=1;$K req[0]=0;exitb[1]=2;" ./run.sh watch_complete engine.pml -DP_RESULT -DP_COMPLETE
C="exitb[0]=1;failb[1]=1;intr=1;" ./run.sh intr_fail engine.pml -DP_RESULT
C="seats=0;sem[0]=1;exitb[0]=1;" ./run.sh sema_zero engine.pml -DN=1 -DP_ROOT
C="$S policy[0]=Always;failb[0]=1;" ./run.sh restart_ok engine.pml -DN=1
C="$S policy[0]=Never;lprobe[0]=1;lfail[0]=1;" ./run.sh live_never_exit engine.pml -DN=1 -DP_RESULT -DNO_IDLE
# clean baselines
C="$D" ./run.sh base3 engine.pml -DN=3 -DR=2 -DP_ORDER -DP_ONCE -DP_RESULT -DP_COMPLETE
C="failb[0]=1;$K" ./run.sh jobfail engine.pml -DP_ORDER -DP_ONCE -DP_RESULT -DP_COMPLETE
C="failb[0]=1;exitb[0]=1;policy[0]=OnFailure;$K" ./run.sh jobretry engine.pml -DP_ORDER -DP_RESULT -DP_COMPLETE
C="$S policy[0]=Always;req[0]=0;$K" ./run.sh svcok engine.pml -DP_ORDER -DP_ONCE -DP_RESULT -DP_COMPLETE
C="exitb[0]=2;watchb[0]=1;$K exitb[1]=2;" ./run.sh watch_dep engine.pml -DFIXGEN -DP_ORDER -DP_RESULT -DP_LOST
