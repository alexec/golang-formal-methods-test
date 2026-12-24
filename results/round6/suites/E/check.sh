#!/usr/bin/env bash
# Runs the real workflow engine, records traces, and lets TLC decide if the model in vb/Kit.tla allows them.
# Exit: 0 all checks pass, 1 TLC found a violation, 2 the suite could not run.
# VB_KEEP=1 keeps the work directory.
set -u
cd "$(dirname "$0")" || exit 2
work="$PWD/.vb-work.$$"
mkdir -p "$work/tmp" "$work/run" || exit 2
cleanup() {
  # kill the task scripts that a broken engine left behind
  cat "$work"/run/*/ev.log 2>/dev/null | awk '($1=="S"||$1=="G") && $4>1 {print $4}' | while read -r p; do
    case "$(readlink "/proc/$p/cwd" 2>/dev/null)" in "$work"/*) kill -9 -- "-$p" "$p" 2>/dev/null ;; esac
  done
  [ -n "${VB_KEEP:-}" ] || rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 2' INT TERM HUP
fail() { echo "check.sh: could not run: $*" >&2; exit 2; }

# The build cache of the unchanged third-party packages. Without it the build is right but slow.
export GOCACHE="$work/gocache"
if ls vb/cache/gocache.tar.zst.* >/dev/null 2>&1 && command -v zstd >/dev/null; then
  cat vb/cache/gocache.tar.zst.* | zstd -dcq | tar -C "$work" -xmf - || rm -rf "$GOCACHE"
fi
mkdir -p "$GOCACHE"
export GOTMPDIR="$work/tmp" TMPDIR="$work/tmp" GOPROXY=off GOTOOLCHAIN=local GOWORK=off CGO_ENABLED=0 GOFLAGS="-mod=readonly -trimpath"
export XDG_CONFIG_HOME="$work/config" # go keeps its counters there

timeout 160 go build -gcflags=all=-dwarf=false -ldflags="-s -w" -o "$work/vbharness" ./internal/vbharness || fail build

timeout -k 5 130 "$work/vbharness" all "$work/run" || fail harness
[ -s "$work/run/KitData.tla" ] || fail "no traces"

cp vb/Kit.tla vb/KitExpect.tla vb/Kit.cfg "$work/run/" || fail copy
(
  cd "$work/run" || exit 2
  exec timeout -k 5 60 java -Xmx1g -XX:-UsePerfData -XX:+UseSerialGC -Djava.io.tmpdir="$work/tmp" -Duser.home="$work/tmp" -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC \
    -workers 1 -metadir "$work/meta" -config Kit.cfg Kit.tla
) >"$work/tlc.log" 2>&1
rc=$?
case $rc in
  0) grep -q "No error has been found" "$work/tlc.log" || { tail -20 "$work/tlc.log"; fail "TLC gave no verdict"; }
     echo "check.sh: all checks pass"; exit 0 ;;
  12) awk '/^<< *"BROKEN"/ {p=1} /^Error/ {exit} p' "$work/tlc.log"
     echo "check.sh: TLC found a violation"; exit 1 ;;
  *) tail -40 "$work/tlc.log"; fail "TLC exit code $rc" ;;
esac
