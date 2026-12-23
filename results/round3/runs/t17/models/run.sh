#!/bin/bash
# run.sh NAME MODULE KIND PROPERTY [CONST=VAL ...]   KIND: INVARIANT or PROPERTY
cd "$(dirname "$0")"; n=$1 m=$2 k=$3 p=$4; shift 4
{ echo "SPECIFICATION Spec"; echo "$k $p"; [ $m = Sema ] && echo "CONSTRAINT Bound"; [ $# -gt 0 ] && { echo CONSTANTS; printf ' %s\n' "${@/=/ = }"; }; } > $n.cfg
java -XX:-UsePerfData -Djava.io.tmpdir=$PWD/tmp -XX:+UseParallelGC -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 2 -metadir tmp/$n -config $n.cfg $m.tla > $n.out 2>&1
r=$(grep -m1 -E "No error has been found|is violated|properties were violated|^Error|rror:" $n.out); echo "$n | $p | $* | $r | $(grep -m1 'distinct states found' $n.out | cut -d, -f1-2)"
