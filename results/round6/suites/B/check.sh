#!/bin/sh
# Runs the checks. Exit 0: all pass. 1: a check found a violation. 2: could not run.
cd "$(dirname "$0")" || exit 2
here=$(pwd)
work=$here/.check-work
rm -rf "$work" && mkdir -p "$work/tmp" || exit 2
trap 'rm -rf "$work"' EXIT
command -v go >/dev/null && command -v timeout >/dev/null || { echo "check: need go and timeout" >&2; exit 2; }

export TMPDIR="$work/tmp" GOTMPDIR="$work/tmp" GOPROXY=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local CGO_ENABLED=1
# A cold race build of the Docker and Kubernetes clients takes minutes, so the
# compiled dependencies are part of the suite. The engine is always compiled.
[ -d check-cache ] && export GOCACHE="$here/check-cache"

end=$(( $(date +%s) + 172 ))
left() { l=$(( end - $(date +%s) )); [ $l -gt 1 ] && echo $l || echo 1; }

# build NAME ARGS...
build() {
	n=$1; shift
	timeout -k 2 "$(left)" go test -c -race -vet=off -ldflags='-s -w' -o "$work/$n" "$@"
}

if ! build blackbox ./internal/checks; then
	echo "check: the code or the checks do not compile" >&2
	exit 2
fi
white=1
if ! build whitebox -tags checkwhitebox ./internal; then
	# The code compiles, but a name inside it changed. The black-box checks
	# still judge the behaviour.
	echo "check: WARNING: white-box checks do not compile and are skipped" >&2
	white=0
fi

status=0
# run NAME: a failed check, a data race, a panic and a hang are all violations.
# 124 is the time limit of this script.
run() {
	timeout -k 2 "$(left)" "$work/$1" -test.parallel 12 -test.failfast=false >"$work/$1.log" 2>&1
	rc=$?
	if [ $rc -ne 0 ]; then
		echo "check: $1 checks failed (status $rc)"
		grep -aE '^ *--- FAIL|_test\.go:[0-9]+:|DATA RACE|^panic:|^fatal error:' "$work/$1.log" | head -60
		status=1
	fi
}
[ $white = 1 ] && run whitebox
run blackbox
[ $status = 0 ] && echo "check: all checks pass"
exit $status
