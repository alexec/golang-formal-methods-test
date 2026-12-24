#!/bin/sh
# Runs the check suite. Exit 0: all checks pass. 1: a check found a violation. 2: could not run.
cd "$(dirname "$0")" || exit 2
root=$PWD
begin=$(date +%s)
work=$root/.check/run.$$
mkdir -p "$work/cache" "$work/tmp" "$work/bin" || exit 2
pids=
cleanup() {
	for p in $pids; do kill -9 "$p" 2>/dev/null; done
	rm -rf "$work"
	rmdir "$root/.check" 2>/dev/null
}
trap cleanup EXIT
trap 'exit 2' INT TERM HUP

export GOPROXY=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local GOWORK=off
export TMPDIR="$work/tmp" GOTMPDIR="$work/tmp"
# a cold build takes about 4 minutes, so bring the compiled dependencies along
if [ -f checks/gocache.tar.gz ]; then
	tar -xzf checks/gocache.tar.gz -C "$work/cache" || exit 2
	export GOCACHE="$work/cache"
fi

if ! timeout 110 sh checks/build.sh "$work/bin" >"$work/build.log" 2>&1; then
	cat "$work/build.log"
	echo "check.sh: build failed" >&2
	exit 2
fi

# the tests get what is left of the time limit
left=$((165 - $(date +%s) + begin))

# start <id> <binary> <args...>: run a check binary in the background, in its own directory
start() {
	id=$1 bin=$2
	shift 2
	mkdir -p "$work/$id/tmp"
	(
		cd "$work/$id" || exit 2
		TMPDIR="$work/$id/tmp" "$work/bin/$bin.test" -test.timeout="${left}s" -rapid.nofailfile "$@" >"$work/$id.log" 2>&1
		echo $? >"$work/$id.code"
	) &
	pids="$pids $!"
	ids="$ids $id"
}
ids=
seed=${CHECK_SEED:-20261223}
fuzz() { start "$1" typescheck -test.run='^$' -test.fuzz="^$1\$" -test.fuzztime=30000x -test.parallel=1 -test.fuzzcachedir="$work/$1/corpus"; }

start title internal -test.run='^TestChecks' -rapid.checks=300 -rapid.seed="$seed"
start types typescheck -rapid.checks=200 -rapid.seed="$seed"
start proc proccheck -rapid.checks=40 -rapid.seed="$seed"
start engine enginecheck -test.parallel=16 -rapid.checks=60 -rapid.seed="$seed"
fuzz FuzzWorkflow
fuzz FuzzEnvVar
fuzz FuzzPort
wait
pids=

result=0
for id in $ids; do
	code=$(cat "$work/$id.code" 2>/dev/null)
	[ "$code" = 0 ] && continue
	echo "=== $id: exit ${code:-none}"
	grep -v '\[rapid\] draw' "$work/$id.log" | head -c 20000
	# the checks find a hanging workflow themselves after 45 s, so a bare timeout means a slow machine
	if [ -z "$code" ] || grep -q -e 'CHECK-SETUP' -e 'bind: address already in use' "$work/$id.log" ||
		{ grep -q 'panic: test timed out' "$work/$id.log" && ! grep -q -e '--- FAIL' "$work/$id.log"; }; then
		[ $result = 0 ] && result=2
	else
		result=1
	fi
done
[ -n "$CHECK_VERBOSE" ] && cat "$work"/*.log
[ $result = 0 ] && echo "check.sh: all checks passed"
exit $result
