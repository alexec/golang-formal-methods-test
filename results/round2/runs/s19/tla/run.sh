#!/bin/bash
# usage: run.sh NAME MODULE "INVARIANTS" "PROPERTIES" CONST=VAL...   (K<-V for substitution)
cd "$(dirname "$0")"; mkdir -p cfg out tmp
n=$1 m=$2 inv=$3 prop=$4; shift 4
{ echo "SPECIFICATION Spec"; echo "CHECK_DEADLOCK FALSE"
  for i in $inv; do echo "INVARIANT $i"; done
  for p in $prop; do echo "PROPERTY $p"; done
  echo "CONSTANTS"; for c in "$@"; do echo "  $c" | sed 's/<-/ <- /;s/=/ = /'; done; } > cfg/$n.cfg
unset _JAVA_OPTIONS JAVA_TOOL_OPTIONS
java -XX:-UsePerfData -XX:+UseParallelGC -Djava.io.tmpdir=$PWD/tmp -cp /opt/vb2-tools/tla2tools.jar \
  tlc2.TLC -workers 1 -metadir tmp/$n -config cfg/$n.cfg $m.tla > out/$n.txt 2>&1
echo "$n: exit $? | $(grep -E 'No error has|is violated|were violated|^Error' out/$n.txt | head -2 | tr '\n' ' ')| $(grep 'distinct states' out/$n.txt | tail -1)"
