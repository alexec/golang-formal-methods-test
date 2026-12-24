#!/usr/bin/env bash
# Checks the Go code of internal/ with go2lean v0.35.0 and Lean 4.
# Exit status: 0 every check passes, 1 a check found a violation, 2 the suite
# could not run (a translation, build or tool failure). See REPORT.md.
set -u
cd "$(dirname "$0")" || exit 2

T=${VB3_TOOLS:-/opt/vb3-tools}
G=${GO2LEAN:-$T/go2lean-0.35/bin/go2lean}
LIB=${GO2LEAN_PROJECT:-$T/go2lean-0.35/smoke}   # a project with the built Go2Lean library
cannot() { echo "CANNOT RUN: $*"; exit 2; }
[ -x "$G" ] || cannot "go2lean v0.35.0 is not at $G"
[ -d "$LIB/.lake/packages/go2lean" ] || cannot "the Go2Lean library is not in $LIB"

W=$(mktemp -d ./.suite.XXXXXX) || cannot "no work directory"
trap 'rm -rf "$W"' EXIT
trap 'exit 2' INT TERM
ROOT=$PWD
A=$ROOT/${W#./}
mkdir -p "$A/m/.lake" "$A/tmp" "$A/gocache" "$A/log"
export TMPDIR=$A/tmp GOCACHE=$A/gocache GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local GOWORK=off
[ -d "$T/lean/elan" ] && export ELAN_HOME=$T/lean/elan PATH=$T/lean/elan/bin:$PATH
export LEAN_NUM_THREADS=2
END=$((SECONDS + 280))
lim() { local n=$((END - SECONDS)); [ $n -gt 0 ] || n=1; timeout -k 5 $n "$@"; }

could_not=0 violations=0
note() { echo "COULD NOT CHECK: $*"; could_not=1; }

# 1. The module: the current source with the contracts merged into it.
(cd verify/prep && lim go build -o "$A/prep" .) || cannot "prep does not build"
M=$A/m
cp verify/kit.mod "$M/go.mod" && cp verify/lean/Suite.lean verify/lean/Check.lean "$M/" || cannot "files of the suite are missing"
cp -a "$LIB/.lake/packages" "$M/.lake/" || cannot "copy of the Lean library"
sed 's/"name": "smoke"/"name": "kit"/' "$LIB/lake-manifest.json" > "$M/lake-manifest.json"
(cd "$M" && "$G" init) > "$A/log/init" 2>&1 || cannot "go2lean init: $(cat "$A/log/init")"
sed -i 's/^roots = \[\]$/roots = [\n  "Suite",\n  "Check",\n]/' "$M/lakefile.toml"

PKGS="verified/envvar verified/hook verified/phase types core loop"
mods="Suite Check" ok=""
for p in $PKGS; do
  k=${p##*/}
  if lim "$A/prep" "$ROOT" "$M" "$k" > "$A/log/prep.$k" 2>&1; then ok="$ok $p"
  else note "$k: $(cat "$A/log/prep.$k")"; fi
done

# The locks of TaskNode: search each schedule of small concurrent programs.
explore() { (cd "$M" && lim "$G" explore ./internal/locks) > "$A/log/locks" 2>&1; }
if lim "$A/prep" "$ROOT" "$M" locks > "$A/log/prep.locks" 2>&1; then
  explore
  sed -n 's/^\.\/internal\/locks: \(.*: no deadlock, no panic and no data race.*\)/HOLDS locks: \1/p' "$A/log/locks"
  if grep -E '^\./internal/locks: \w+: [A-Z]{4,}' "$A/log/locks" > "$A/v"; then
    sed 's/^/VIOLATION locks: /' "$A/v"; violations=1
  fi
  [ "$(grep -cE '^\./internal/locks: \w+: ([A-Z]{4,}|no deadlock)' "$A/log/locks")" = 4 ] ||
    note "locks: $(head -c 1000 "$A/log/locks")"
else note "locks: $(cat "$A/log/prep.locks")"; fi

# 2. Translate each package.
built=""
for p in $ok; do
  k=${p##*/}
  if (cd "$M" && lim "$G" gen "./internal/$p") > "$A/log/gen.$k" 2>&1; then built="$built $p"
  else note "$k does not translate: $(head -c 1500 "$A/log/gen.$k")"; fi
done
proofs="" checks=""
for p in $built; do
  k=${p##*/}
  if lim "$A/prep" proofs "$ROOT" "$M" "internal/$p" "$k" > "$A/log/proofs.$k" 2>&1; then
    proofs="$proofs $p"; mods="$mods internal.${p//\//.}.${k}_gen"
  else note "$k: $(cat "$A/log/proofs.$k")"; continue; fi
  if [ -f "verify/lean/${k}_checks.lean" ]; then
    cp "verify/lean/${k}_checks.lean" "$M/internal/$p/"; checks="$checks $p"
  fi
done

# 3. Compile the models.
if ! (cd "$M" && lim lake build $mods) > "$A/log/build" 2>&1; then
  note "the models do not build: $(grep -A5 '^error' "$A/log/build" | head -c 1500)"
fi

# 4. Bounded checks: the model on each input of a finite set.
run_checks() {
  local k=${1##*/}
  (cd "$M" && lim lake env lean "internal/$1/${k}_checks.lean") > "$A/log/checks.$k" 2>&1
}
for p in $checks; do run_checks "$p" & done
# 5. Proofs of the contracts, for all inputs. envvar is first: types uses it.
run_proofs() {
  local k=${1##*/}
  (cd "$M" && lim lake build "internal.${1//\//.}.${k}_proofs") > "$A/log/proved.$k" 2>&1
}
run_proofs verified/envvar
others=$(for p in $proofs; do [ "$p" = verified/envvar ] || echo "$p"; done)
for p in $others; do run_proofs "$p"; done
wait

for p in $checks; do
  k=${p##*/} l=$A/log/checks.${p##*/}
  grep -h '^HOLDS' "$l"
  sed -n 's/^.*error: VIOLATION/VIOLATION/p' "$l" > "$A/v"
  if [ -s "$A/v" ]; then cut -c1-600 "$A/v"; violations=1; fi
  want=$(grep -c '^run_cmd' "$M/internal/$p/${k}_checks.lean")
  got=$(grep -c 'HOLDS\|VIOLATION' "$l")
  [ "$want" = "$got" ] || note "$k: $got of $want bounded checks ran: $(grep -A4 'error' "$l" | grep -v 'VIOLATION\|PLACEHOLDER' | head -c 1000)"
done

for p in $proofs; do
  k=${p##*/} l=$A/log/proved.${p##*/} f=$M/internal/$p/${p##*/}_proofs.lean
  # name of the contract of each line with an error
  grep -o "^error: internal/$p/${k}_proofs.lean:[0-9]*:[0-9]*: .*" "$l" | while IFS=: read -r _ _ n _ msg; do
    c=$(head -n "$n" "$f" | sed -n 's/^-- CONTRACT //p' | tail -1)
    case "$msg" in
      *"suite: this condition"*) echo "VIOLATION $c: the contract is not proved" ;;
      *) echo "ERROR $c:$msg" ;;
    esac
  done | sort -u > "$A/v"
  grep '^VIOLATION' "$A/v" && violations=1
  # an error that is not a failed condition (a timeout, a name that is gone)
  grep '^ERROR' "$A/v" | cut -c1-400 > "$A/e"
  [ -s "$A/e" ] && note "$k: $(cat "$A/e")"
  for c in $(sed -n 's/^-- CONTRACT //p' "$f"); do
    n=${c#*.}
    if grep -q "'internal\.[a-z.]*\.$n\.correct' \(depends on axioms: \[[a-zA-Z., ]*\]\|does not depend\)" "$l"; then
      if grep "\.$n\.correct' depends on axioms" "$l" | grep -q 'sorryAx\|ofReduceBool\|native'; then
        grep -q " $c:" "$A/v" || note "$c: the proof uses an axiom that is not permitted"
      else echo "PROVED $c"; fi
    elif ! grep -q " $c:" "$A/v"; then note "$c: no result of its proof"; fi
  done
done

[ $SECONDS -ge $END ] && note "the time limit"
if [ $violations = 1 ]; then echo "RESULT: a check found a violation"; exit 1; fi
if [ $could_not = 1 ]; then echo "RESULT: the suite could not run all its checks"; exit 2; fi
echo "RESULT: every check passes"
exit 0
