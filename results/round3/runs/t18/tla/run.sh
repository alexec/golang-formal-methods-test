#!/bin/bash
# run.sh NAME [timeout] : TLC, all scratch kept in this directory
cd "$(dirname "$0")"
timeout ${2:-120} java -Djava.io.tmpdir=$PWD/tmp -Xmx3g -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 4 -metadir tmp/$1 -config $1.cfg $1.tla > $1.out 2>&1
echo "$1 exit=$? $(grep -E 'is violated|No error has been found|Error: [^T]|Parse|depth' $1.out | head -3 | tr '\n' '|') $(grep 'distinct states found' $1.out | tail -1)"
