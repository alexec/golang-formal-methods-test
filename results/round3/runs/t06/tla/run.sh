#!/bin/bash
# usage: run.sh MODULE...   (output in out/)
cd "$(dirname "$0")"; mkdir -p out tmp
for m in "$@"; do
 timeout 150 java -XX:+UseParallelGC -Djava.io.tmpdir=$PWD/tmp -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 4 -metadir tmp/$m -config $m.cfg $m.tla > out/$m.txt 2>&1
 echo "$m rc=$? $(grep -m1 -E 'Error: |No error' out/$m.txt) | $(grep -E 'distinct states' out/$m.txt | tail -1)"
done
