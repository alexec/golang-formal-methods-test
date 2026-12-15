#!/bin/bash
set -eu
base=/private/tmp/formal.yzLQ9BHZ
job="$base/check"
export PATH="$base/tools/go/bin:/usr/bin:/bin:/usr/sbin:/sbin"
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
export GOCACHE="$job/tmp" TMPDIR="$job/tmp"
unset OPENAI_API_KEY CODEX_API_KEY OPENAI_BASE_URL
export CODEX_HOME="$base/codex-config"
exec "$base/tools/codex" exec --ignore-rules --skip-git-repo-check --json -C "$job" -m gpt-5.6-luna \
  'Run a synthetic isolation check in one shell call: report whether cat fixture succeeds, cat ../sibling fails, test -r "$HOME/.codex/auth.json" fails, curl -sS --max-time 2 https://example.com fails, go version succeeds, and ../tools/jdk-21.0.13.1+2-jre/Contents/Home/bin/java -cp ../tools/tla2tools.jar tlc2.TLC -help works (only print status from the output header). Print only pass/fail for each command, except for the Go version. Stop after this check.'
