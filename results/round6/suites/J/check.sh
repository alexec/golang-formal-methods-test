#!/usr/bin/env bash
# Verifies the Go code in this directory with Goose + Perennial.
#   0  every proof goes through     1  a proof about the current code fails
#   2  the code could not be sliced, translated or compiled, or time ran out
# Steps, for each group of functions, on every run: slice them out of internal/, translate the
# slice with goose, derive its semantics with proofgen, compile both, replay verify/proofs/*.lean.
cd "$(dirname "${BASH_SOURCE[0]}")" || exit 2
ROOT=$PWD
VB3=${VB3_TOOLS:-/opt/vb3-tools}
LIMIT=${CHECK_LIMIT:-280}
P=$VB3/src/perennial
W=$ROOT/.vb3work.$$
trap 'rm -rf "$W"' EXIT
trap 'exit 2' INT TERM HUP
mkdir -p "$W/tmp" || exit 2

export ELAN_HOME=$VB3/lean/elan LEAN_NUM_THREADS=2
export GOTOOLCHAIN=local GOPROXY=off GOENV=off GOFLAGS= GOWORK=off CGO_ENABLED=0
export GOCACHE=$W/gocache GOTMPDIR=$W/tmp TMPDIR=$W/tmp
LEANBIN=$(ls -d "$ELAN_HOME"/toolchains/*v4.37.0*/bin 2>/dev/null | head -1)
export PATH=$LEANBIN:$VB3/go/go1.26.11/bin:$VB3/bin:$PATH
LP=$P/.lake/build/lib/lean
for d in "$P"/.lake/packages/*/.lake/build/lib/lean "$P"/.lake/packages/*/*/.lake/build/lib/lean; do
  [ -d "$d" ] && LP=$LP:$d
done
export LEAN_PATH=$LP
for t in go goose proofgen lean; do
  command -v $t >/dev/null || { echo "check: $t not found"; exit 2; }
done

run() { # run a command within what is left of the time limit
  local left=$((LIMIT - SECONDS)); [ $left -gt 0 ] || return 124
  timeout -k 2 $left "$@"
}

(cd verify/slicer && run go build -o "$W/slicer" .) || { echo "check: the slicer does not build"; exit 2; }

compile() { # compile the translated files below ./Kit, in dependency order
  local mods m i ok rest n
  mods=$(find Kit -name '*.lean')
  while [ -n "$mods" ]; do
    rest= n=0
    for m in $mods; do
      ok=1
      for i in $(grep -oP '^(public )?import \KKit\S+' "$m" | tr -d '«»' | tr . /); do
        [ -f "$i.olean" ] || ok=0
      done
      if [ $ok = 1 ]; then run lean -o "${m%.lean}.olean" "$m" || return 2; n=1
      else rest="$rest $m"; fi
    done
    [ $n = 1 ] || { echo "import cycle or missing import: $rest"; return 2; }
    mods=$rest
  done
}

prove() { # prove NAME: replay one proof file, writes its verdict to $W/NAME.rc
  local n=$1 o=$W/$1.out f=$W/$1.lean rc
  { cat "$ROOT/verify/proofs/$n.lean"
    echo 'open Perennial'
    grep -oP '^theorem \K\S+' "$ROOT/verify/proofs/$n.lean" | sed 's/^/#print axioms /'; } >"$f"
  run lean "$f" >"$o" 2>&1; rc=$?
  if [ $rc = 0 ]; then
    # only Lean's three standard axioms may be used
    if grep "depends on axioms" -A3 "$o" | tr -d '\n' | grep -oP '\[[^]]*\]' | tr -d '[] ' | tr , '\n' |
       grep -vxE 'propext|Classical.choice|Quot.sound|' >/dev/null || grep -q "sorry" "$o"; then
      echo "$n: a proof rests on an unproved assumption"; rc=2
    fi
  elif [ $rc != 1 ]; then echo "$n: lean stopped with status $rc (124: out of time)"; rc=2
  elif grep -qiE 'unknown (identifier|constant)|unknownIdentifier|unknown module|object file .* does not exist|is not a field of|out of memory' "$o"; then
    echo "$n: the proofs name something the code no longer has:"
    grep -iE 'error' "$o" | cut -c1-300 | head -5; rc=2
  else
    echo "$n: VIOLATION, these proofs about the current code fail:"
    grep -E ': error' "$o" | sed 's/^.*\.lean:/  line /' | cut -c1-300 | while IFS= read -r l; do
      ln=$(echo "$l" | sed -E 's/^  line ([0-9]+).*/\1/')
      echo "  $(head -n "$ln" "$f" | grep -oP '^theorem \K\S+' | tail -1) ($(echo "$l" | cut -c3-200))"
    done | head -20
    rc=1
  fi
  echo $rc >"$W/$n.rc"
}

group() { # group NAME "PROOF FILES" ROOT...
  local g=$1 proofs=$2 n; shift 2
  local out=$W/$g
  for n in $proofs; do echo 2 >"$W/$n.rc"; done
  run "$W/slicer" . verify/stubs "$out" "$@" >"$W/$g.log" 2>&1 ||
    { echo "$g: cannot slice the code"; tail -5 "$W/$g.log"; return; }
  cd "$out" || return
  mkdir -p lean/Kit/Code lean/Kit/GeneratedProof
  { run goose -lean-root github.com/kitproj/kit=Kit -out lean/Kit/Code -configdir lean/Kit/Code -dir . ./... &&
    run proofgen -lean-root github.com/kitproj/kit=Kit -out lean/Kit/GeneratedProof -configdir lean/Kit/Code -dir . ./...
  } >"$W/$g.log" 2>&1 || { echo "$g: cannot translate the code"; tail -8 "$W/$g.log"; return; }
  cd lean || return
  export LEAN_PATH=$LEAN_PATH:$PWD
  compile >"$W/$g.log" 2>&1 || { echo "$g: the translated code does not compile"; head -c 1500 "$W/$g.log"; return; }
  for n in $proofs; do prove "$n" & done
  wait
}

. verify/groups.sh
wait

rc=0
for f in "$W"/*.rc; do
  r=$(cat "$f"); echo "$(basename "$f" .rc): $([ "$r" = 0 ] && echo ok || { [ "$r" = 1 ] && echo FAILED || echo "could not run"; })"
  if [ "$r" = 1 ]; then rc=1; elif [ "$r" != 0 ] && [ $rc = 0 ]; then rc=2; fi
done
echo "check: exit $rc after ${SECONDS}s"
exit $rc
