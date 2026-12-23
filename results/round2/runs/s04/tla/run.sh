#!/bin/bash
# run every model; logs go to out/
cd "$(dirname "$0")"; mkdir -p out
t(){ timeout 150 java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 4 -metadir "out/states/$3" -config "$2.cfg" "$1.tla" > "out/$3.log" 2>&1
 echo "$3: $(grep -E 'Invariant .* violated|No error has been found|^Error|states generated,' out/$3.log | grep -v 'behavior up to' | tail -3 | tr '\n' ' ')"; }
if [ $# -gt 0 ]; then for m in "$@"; do t $m $m $m; done; exit; fi
for c in Dag_FALSE Dag_Start Dag_TRUE; do t Dag $c $c; done
for c in Ports_*.cfg; do c=${c%.cfg}; t Ports $c $c; done
for c in MC_*.cfg; do c=${c%.cfg}; t $c $c $c; done
rm -rf out/states
