#!/bin/bash
# gen.sh NAME INVARIANT FIX CAP MAXRUNS PROMPT STALL REQUESTED SEATS EDITS ; then per-task records on stdin (TLA function bodies)
cd "$(dirname "$0")"; n=$1
{ echo "---- MODULE $n ----"; echo "EXTENDS Engine"; cat
echo "cFix == $3"; echo "cReq == $8"; echo "===="; } > $n.tla
{ echo "SPECIFICATION Spec"; echo "INVARIANT $2"; echo "CONSTRAINT Bound"; echo "CHECK_DEADLOCK FALSE"; echo "CONSTANTS"
for c in Tasks Parents Children Typ Ports RProbe LProbe Policy Sema Out POut Edits; do echo " $c <- c$c"; done
echo " Fix <- cFix"; echo " Requested <- cReq"; echo " Cap = $4"; echo " MaxRuns = $5"; echo " Prompt = $6"; echo " Stall = $7"; echo " Seats = $9"; } > $n.cfg
