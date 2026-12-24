#!/bin/sh
# Builds the check binaries into $1. Used by check.sh, and by checks/pack.sh to fill the build cache.
# The flags are part of the cache key: change them only together with a new gocache.tar.gz.
set -e
for p in internal checks/typescheck checks/enginecheck checks/proccheck; do
	go test -c -race -vet=off -gcflags=all=-dwarf=false -ldflags='-s -w' -o "$1/$(basename $p).test" "./$p"
done
