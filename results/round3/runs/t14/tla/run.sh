#!/bin/bash
# usage: run.sh label module inv|prop|dead name "CONST=val ..." ; runs one TLC check
cd /home/user/w-40586cbb/tla; L=$1 M=$2 K=$3 P=$4 C=$5
{ echo "SPECIFICATION Spec"; for c in $C; do echo "CONSTANT ${c/=/ = }"; done
  case $K in inv) echo "INVARIANT $P";; prop) echo "PROPERTY $P";; esac; } > logs/$L.cfg
D=-deadlock; [ $K = dead ] && D=
java -Djava.io.tmpdir=$PWD/logs -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC $D -workers 1 -metadir logs/$L.d -config logs/$L.cfg $M.tla > logs/$L.log 2>&1
R=$(grep -m1 -E 'is violated|properties were violated|Deadlock reached|No error has been found|^Error|rror:' logs/$L.log)
echo "$L | $P | $C | $R | $(grep -oE '[0-9,]+ distinct states found' logs/$L.log|tail -1)"
