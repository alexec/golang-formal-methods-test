#!/bin/sh
export PATH="$PATH:$(go env GOPATH)/bin"
{ staticcheck ./internal/... 2>&1; golangci-lint run --default=all --allow-parallel-runners --max-issues-per-linter=0 --max-same-issues=0 ./internal/... 2>&1; true; } \
 | sed -nE 's/^(internal\/[^:]+\.go):[0-9]+:[0-9]+: (.*)$/\1 \2/p' | sed -E 's/line [0-9]+/line N/g' | sort
