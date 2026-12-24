#!/bin/bash
# usage: run.sh NAME MODULE SPECLINE PROPLINE [CONST...]
cd "$(dirname "$0")"; name=$1 mod=$2 spec=$3 prop=$4; shift 4
{ echo "$spec"; echo "$prop"; for c in "$@"; do echo "CONSTANT $c"; done; } > $name.cfg
mkdir -p out meta
java -Djava.io.tmpdir="$PWD/meta" -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -deadlock -workers 1 -metadir meta/$name -config $name.cfg $mod.tla > out/$name.txt 2>&1
printf '%-24s exit=%-3s %s | %s\n' "$name" $? "$(grep -m1 -E '^Error:|No error has been' out/$name.txt)" "$(grep -E 'distinct states found' out/$name.txt | tail -1)"
