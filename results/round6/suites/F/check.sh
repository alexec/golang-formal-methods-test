#!/bin/sh
# Drives the real engine, then lets SPIN decide whether spincheck/engine.pml
# allows what it did. Exit 0: all checks pass, 1: a violation, 2: could not run.
cd "$(dirname "$0")" || exit 2
root=$(pwd)
work=$root/.spin-work.$$
trap 'rm -rf "$work"' EXIT
trap 'exit 2' INT TERM HUP
rm -rf "$work"
mkdir -p "$work/run" "$work/tmp" || exit 2
export TMPDIR="$work/tmp" GOTMPDIR="$work/tmp" GOPROXY=off GOFLAGS=-mod=readonly GOTOOLCHAIN=local

fail() { echo "check.sh: could not run: $1" >&2; exit 2; }

go build -buildvcs=false -o "$work/harness" ./spincheck/harness || fail "go build"
# shellcheck disable=SC2086 # CHECK_ONLY is a list of scenario names, for debugging
"$work/harness" run "$work/run" $CHECK_ONLY || fail "harness"
"$work/harness" encode "$work/run" spincheck/expected.txt "$work/data.h" >"$work/encode.out" || fail "encode"
[ -z "$KEEP" ] || { rm -rf "$KEEP"; cp -r "$work" "$KEEP"; }

cp spincheck/engine.pml "$work/" && cd "$work" || fail "copy"
spin -a engine.pml >spin.out 2>&1 && [ -f pan.c ] || { cat spin.out; fail "spin"; }
gcc -O1 -w -DSAFETY -DNOREDUCE -DVECTORSZ=2048 -o pan pan.c 2>gcc.out || { cat gcc.out; fail "gcc"; }
./pan -m1000000 -c0 >pan.out 2>&1 || { cat pan.out; fail "pan"; }

errors=$(sed -n 's/.*errors: *\([0-9][0-9]*\).*/\1/p' pan.out)
[ -n "$errors" ] || { cat pan.out; fail "no result from pan"; }
if [ "$errors" -gt 0 ]; then
  grep -E '^(VIOLATION|  got: |  want: )' pan.out
  cat encode.out
  echo "check.sh: SPIN found $errors violation(s)"
  exit 1
fi
# no errors: make sure that SPIN looked at everything
want=$(sed -n 's/^#define NS //p' data.h)
got=$(grep -c '^ACCEPTED' pan.out)
[ "$want" = "$got" ] && grep -q VALUES-DONE pan.out && ! grep -q 'max search depth too small' pan.out ||
  { cat pan.out; fail "SPIN accepted $got of $want scenarios"; }
[ ! -s encode.out ] || [ -n "$CHECK_ONLY" ] || { cat encode.out; fail "scenarios were not run"; }
echo "check.sh: SPIN accepted $got scenarios and $(sed -n 's/^#define NOBS //p' data.h) values"
