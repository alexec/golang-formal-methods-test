#!/bin/bash
# Translates the Go code in this directory to Gobra and verifies it.
# exit 0: all proved; 1: a check found a violation; 2: something could not be checked.
cd "$(dirname "$0")" || exit 2
T=/opt/vb3-tools
export PATH=$T/bin:/usr/local/go/bin:$PATH GOTOOLCHAIN=local GOPROXY=off GOFLAGS= GOWORK=off
W=$(mktemp -d "$PWD/.gobra-work.XXXXXX") || exit 2
trap '[ -n "$KEEP" ] || rm -rf "$W"' EXIT
export GOCACHE=$W/gocache TMPDIR=$W
unset JAVA_TOOL_OPTIONS _JAVA_OPTIONS
export JAVA_TOOL_OPTIONS="-Djava.io.tmpdir=$W -XX:+UseSerialGC -XX:+UnlockDiagnosticVMOptions -XX:-BytecodeVerificationRemote"
# suite.bin is gobra_suite/*.go, built before; if it does not start here, build again.
S=gobra_suite/suite.bin
if ! "$S" version >/dev/null 2>&1; then
  S=$W/suite
  (cd gobra_suite && go build -o "$S" .) || exit 2
fi
"$S" . "$W" "${BUDGET:-$((282 - SECONDS))}"
rc=$?
case $rc in 0|1|2) exit $rc ;; *) exit 2 ;; esac
