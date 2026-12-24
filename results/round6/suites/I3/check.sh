#!/usr/bin/env bash
# Checks internal/ with go2lean v0.36.0 and Lean 4. See REPORT.md.
# Exit 0: every check passes. 1: a violation. 2: the checks could not run.
set -u
cd "$(dirname "$0")" || exit 2
VB=${VB3_TOOLS:-/opt/vb3-tools}
G2L=$VB/go2lean-0.36/bin/go2lean
SMOKE=$VB/go2lean-0.36/smoke
export ELAN_HOME=$VB/lean/elan PATH=$VB/lean/elan/bin:$PATH LEAN_NUM_THREADS=2
export GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local GOWORK=off

W=$(mktemp -d ./.check-XXXXXX) || exit 2
W=$(cd "$W" && pwd)
export GOCACHE=$W/gocache TMPDIR=$W/tmp
mkdir -p "$TMPDIR"
trap 'if [ -z "${KEEP:-}" ]; then chmod -R u+w "$W" 2>/dev/null; rm -rf "$W"; fi' EXIT
start=$SECONDS
cannot() { echo "CANNOT RUN: $*"; exit 2; }
left() { local l=$((280 - (SECONDS - start))); [ "$l" -gt 1 ] && echo "$l" || echo 1; }

# 1. rewrite the current source into the subset of go2lean, and add the checks
(cd verify/extract && GO111MODULE=off go build -o "$W/extract" main.go) || cannot "the extractor does not build"
P=$W/p
mkdir -p "$P/internal/core" "$P/internal/conc" "$P/internal/util" || cannot "no work directory"
cp go.mod go.sum "$P/" && cp verify/lakefile.toml "$SMOKE/lake-manifest.json" "$SMOKE/lean-toolchain" "$P/" || cannot "copy"
mkdir "$P/.lake" && cp -a "$SMOKE/.lake/packages" "$P/.lake/" || cannot "copy of the Lean library"
"$W/extract" types . "$P" || cannot "the source of internal/types or internal/util"
"$W/extract" core . "$P/internal/core/core.go" || cannot "the source of internal"
for p in types core conc util; do cp verify/checks/$p/*.go "$P/internal/$p/" || cannot "copy"; done

# 2. translate to Lean and build the models
cd "$P" || exit 2
timeout "$(left)" "$G2L" gen ./internal/types ./internal/core ./internal/conc ./internal/util >"$W/gen.log" 2>&1 || { cat "$W/gen.log"; cannot "translation by go2lean"; }
timeout "$(left)" lake build internal.types.types_gen internal.core.core_gen internal.conc.conc_gen internal.util.util_gen >"$W/build.log" 2>&1 ||
  { grep -A5 '^error' "$W/build.log" | head -40; cannot "the Lean model does not build"; }

# 3. the checks, side by side
for p in types core util; do
  names=$(sed -n 's/^func \(C_[A-Za-z0-9]*\)() bool.*/\1/p' internal/$p/zz_checks.go)
  {
    echo "import internal.$p.${p}_gen"
    echo "open Go2Lean"
    echo 'def zShow (n : String) (r : GoM Bool) : IO Unit := IO.println (match r with'
    echo '  | .ok true => s!"PASS {n}"'
    echo '  | .ok false => s!"VIOLATION {n}: the property is false"'
    echo '  | .error (.panic m) => if (m.splitOn "go2lean:").length > 1 then s!"UNKNOWN {n}: {repr m}" else s!"VIOLATION {n}: panic {repr m}"'
    echo '  | .error e => s!"VIOLATION {n}: {repr e}")'
    for n in $names; do echo "#eval zShow \"$p.$n\" internal.$p.$n"; done
  } >"eval_$p.lean"
  echo "$names" | sed '/^$/d' | wc -l >"$W/$p.count"
  (timeout "$(left)" lake env lean "eval_$p.lean" >"$W/eval_$p.log" 2>&1; echo $? >"$W/eval_$p.rc") &
done
us=$(sed -n 's/^func \(U_[A-Za-z0-9]*\)(.*/\1/p' internal/types/zz_checks.go)
{
  echo "import internal.types.types_gen"
  echo "open Go2Lean Std.WP"
  for u in $us; do
    d=$("$W/extract" defs "internal.types.$u" internal/types/types_gen.lean internal/verified/*/*_gen.lean) || cannot "definitions of $u"
    echo "theorem internal.types.$u.correct : internal.types.$u.spec := by"
    echo "  intros"
    echo "  go_verify [$d]"
    echo "#print axioms internal.types.$u.correct"
  done
} >prove_types.lean
(timeout "$(left)" lake env lean -Dexperimental.vcgen=true prove_types.lean >"$W/prove_types.log" 2>&1; echo $? >"$W/prove_types.rc") &
(timeout "$(left)" "$G2L" explore ./internal/conc >"$W/explore.log" 2>&1; echo $? >"$W/explore.rc") &
(timeout "$(left)" lake env lean -Dexperimental.vcgen=true internal/conc/conc_proofs.lean >"$W/conc.log" 2>&1; echo $? >"$W/conc.rc") &
wait

# 4. the verdict
bad=0 unknown=0
for p in types core util; do
  grep '^VIOLATION' "$W/eval_$p.log" && bad=1
  n=$(grep -c '^PASS\|^VIOLATION' "$W/eval_$p.log")
  if [ "$n" != "$(cat "$W/$p.count")" ] || [ "$n" = 0 ]; then
    echo "package $p: $n of $(cat "$W/$p.count") checks ran"; grep -v '^PASS\|PLACEHOLDER' "$W/eval_$p.log" | head -20; unknown=1
  else
    echo "package $p: $n checks ran"
  fi
done
if grep -E 'DEADLOCK|PANIC|DATA RACE' "$W/explore.log"; then
  cat "$W/explore.log"; echo "VIOLATION conc"; bad=1
elif [ "$(cat "$W/explore.rc")" != 0 ]; then
  cat "$W/explore.log"; unknown=1
else
  cat "$W/explore.log"
  if [ "$(cat "$W/conc.rc")" != 0 ] || grep -q 'sorry' "$W/conc.log"; then
    head -20 "$W/conc.log"; echo "the safety proofs of package conc failed"; unknown=1
  else
    echo "package conc: the safety proofs hold"
  fi
fi
n=$(grep -c 'depends on axioms: \[propext, Classical.choice, Quot.sound\]' "$W/prove_types.log")
if [ "$(cat "$W/prove_types.rc")" != 0 ] || [ "$n" != "$(echo "$us" | wc -l)" ]; then
  grep -A12 'error' "$W/prove_types.log" | head -40; echo "a proof for all inputs failed, and the examples found no counterexample unless listed above"; unknown=1
else
  echo "package types: $n contracts proved for all inputs"
fi
echo "time: $((SECONDS - start)) s"
[ $bad = 1 ] && { echo "RESULT: violation"; exit 1; }
[ $unknown = 1 ] && cannot "a check gave no answer"
echo "RESULT: pass"
exit 0
