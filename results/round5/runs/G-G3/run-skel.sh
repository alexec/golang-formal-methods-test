#!/bin/bash
# usage: ./run-skel.sh   (from this directory)
export TMPDIR=$PWD/tmp GOPROXY=off PATH=/opt/vb3-tools/bin:$PATH
for d in skel/*/; do n=$(basename $d); o=$PWD/gomela-out/skel_$n; rm -rf $o
echo "=== $n"; gomela $o ./skel/$n 2>&1 | tail -15; cat $o/verification.csv; tail -n +2 $o/log.csv; done
