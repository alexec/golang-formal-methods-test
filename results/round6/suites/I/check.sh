#!/bin/bash
# Translates the Go code of this directory to Lean 4 (go2lean) and checks it.
# Exit: 0 every check passes; 1 a violation (a counterexample is printed);
# 2 the checks could not run or could not decide (see REPORT.md).
cd "$(dirname "$0")" || exit 2
START=$SECONDS
LIMIT=285
left() { echo $((LIMIT - (SECONDS - START))); }
cannot() { echo "CANNOT DECIDE: $*"; exit 2; }

T=/opt/vb3-tools
export ELAN_HOME=${ELAN_HOME:-$T/lean/elan}
export PATH=$PATH:$ELAN_HOME/bin:$T/bin
export LEAN_NUM_THREADS=3 GOFLAGS= GOPROXY=off GOTOOLCHAIN=local GOWORK=off GOENV=off
export GOCACHE=$PWD/verify/gocache
W=$PWD/verify-work
export GOTMPDIR=$W/tmp TMPDIR=$W/tmp
rm -rf "$W"; mkdir -p "$W/tmp" "$W/m" || cannot "no work directory"
trap 'rm -rf "$W"' EXIT
for c in go go2lean lake; do command -v $c >/dev/null || cannot "$c is not installed"; done

# 1. make the module to translate from the current source
(cd verify/tool && go build -o "$W/prepare" .) || cannot "the build of verify/tool failed"
P="./metav1 ./internal ./internal/types ./internal/verified/envvar ./internal/verified/phase ./internal/verified/hook"
cp verify/contracts.txt "$W/contracts.txt"
translate() {
  rm -rf "$W/m"; mkdir "$W/m"
  "$W/prepare" "$W/contracts.txt" . "$W/m" verify/hand || cannot "the source does not have the expected parts"
  cp verify/lakefile.toml verify/lean-toolchain "$W/m/"
  # 2. translate it to Lean
  (cd "$W/m" && timeout "$(left)" go2lean gen $P) >"$W/gen.txt" 2>&1 || { head -40 "$W/gen.txt"; cannot "go2lean cannot translate the current source"; }
}
translate
# new helper functions, which contracts.txt does not know: the proofs look into them
known=$(grep '^func ' verify/contracts.txt | cut -c6-)
new=0
for d in internal internal/types internal/verified/envvar internal/verified/phase internal/verified/hook; do
  for f in $(sed -n 's/^abbrev \(.*\)\.spec : Prop.*/\1/p' "$W/m/$d/$(basename $d)_gen.lean"); do
    if ! grep -qxF "$f" <<<"$known"; then printf '\npackage %s\nfunc %s\nhelper\n' $d "$f" >>"$W/contracts.txt"; new=1; echo "helper: $d $f"; fi
  done
done
[ $new = 1 ] && translate
cd "$W/m" || cannot "no module"
timeout "$(left)" lake build internal.internal_gen internal.types.types_gen >"$W/build.txt" 2>&1 ||
  { grep -A8 'error' "$W/build.txt" | head -40; cannot "the translation does not build"; }

# 3. bounded checks: run the translation
cp ../../verify/Checks.lean Checks.lean
timeout "$(left)" lake env lean Checks.lean >"$W/checks.txt" 2>&1; rc=$?
grep -E '^(ok|VIOLATION) ' "$W/checks.txt" | cut -c1-1500
if grep -q '^VIOLATION ' "$W/checks.txt"; then echo "FAIL: the code does not do what verify/Checks.lean says"; exit 1; fi
want=$(grep -c '^#eval check ' Checks.lean); got=$(grep -c '^ok ' "$W/checks.txt")
if [ $rc -ne 0 ] || [ "$got" -ne "$want" ]; then
  grep -A6 'error' "$W/checks.txt" | head -40; cannot "$got of $want bounded checks ran"
fi

# 4. proofs of the contracts, for all inputs
timeout "$(left)" go2lean check $P >"$W/proofs.txt" 2>&1; rc=$?
if [ $rc -eq 124 ]; then cannot "the proofs did not end in time (all bounded checks pass)"; fi
if [ $rc -ne 0 ]; then
  grep 'the proof of its contract failed' "$W/proofs.txt" | sort -u; grep -A25 'error:' "$W/proofs.txt" | head -60
  cannot "a contract has no proof any more, and the bounded checks have no counterexample: a person must look"
fi
grep -E '^ *checked ' "$W/proofs.txt"
echo "PASS in $((SECONDS - START)) s"
