. /home/user/w-f036f5b8/.env.sh
cd $W/internal
one() { n=$1; c=$2; timeout 170 $W/.tmp/i.test -test.run "^$n\$" -test.v -rapid.nofailfile -rapid.checks=$c -rapid.shrinktime=${3:-8s} > $W/.tmp/out/$n.log 2>&1; }
export -f one
printf '%s\n' "TestRapid2StalledNever 6" "TestRapid2ReadyBeforeProbe 6" "TestRapid2WatchTarget 12" "TestRapid2WatchRename 8" "TestRapid2ProbeHang 5" "TestRapid2StaleProbe 5" "TestRapid2ProbePanic 10" "TestConfirmOrphan 1" "TestRapidWorkflow 600 10s" | xargs -P 4 -I{} bash -c 'one {} 3s'
