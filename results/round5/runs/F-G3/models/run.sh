#!/bin/bash
# usage: run.sh <name> <model.pml> [-Dspin opts...] ; verifies, and on error writes the trail
cd "$(dirname "$0")"; n=$1; m=$2; shift 2
mkdir -p out/$n; { [ -n "$C" ] && echo "#define CFG $C"; cat $m; } > out/$n/m.pml; cd out/$n; rm -f *.trail pan*
spin "$@" -a m.pml > spin.txt 2>&1 || { cat spin.txt; exit 1; }
gcc -O2 -w -DVECTORSZ=2048 -DMEMLIM=4000 -DBFS_NONE $GCCX -o pan pan.c || exit 1
timeout ${T:-120} ./pan -m2000000 $PANX > pan.txt 2>&1
grep -E "errors:|^pan:|states, stored|error:|truncated" pan.txt | tr '\n' '|'; echo " [$n]"
[ -f m.pml.trail ] && spin -t -p -g -w "$@" m.pml > trail.txt 2>&1
rm -f pan pan.[bchmpt] pan.pre; true
