#!/bin/sh
# Rebuilds checks/gocache.tar.gz: the compiled dependencies, so that check.sh needs no 4 minute cold build.
# Run from the repository root, only after a change of the Go version, go.mod or the build flags.
set -e
w=$PWD/.check/pack
rm -rf "$w"
mkdir -p "$w/cache" "$w/bin" "$w/tmp"
GOCACHE=$w/cache GOTMPDIR=$w/tmp TMPDIR=$w/tmp GOPROXY=off GOFLAGS=-mod=readonly sh checks/build.sh "$w/bin"
tar -C "$w/cache" -czf checks/gocache.tar.gz .
rm -rf "$w"
