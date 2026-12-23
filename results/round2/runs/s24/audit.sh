#!/bin/sh
# usage: ./audit.sh <go test args>; keeps all files in this directory
cd "$(dirname "$0")" || exit 1
export TMPDIR=$PWD/.tmp GOCACHE=$PWD/.gocache GOPROXY=off GOFLAGS=-mod=readonly
exec go test -timeout 120s "$@"
