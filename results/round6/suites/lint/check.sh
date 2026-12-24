#!/bin/sh
# fail when the standard linters report something the clean code did not
./lint.sh > .lint.now
new=$(comm -13 baseline.txt .lint.now)
[ -z "$new" ] || { echo "$new"; exit 1; }
