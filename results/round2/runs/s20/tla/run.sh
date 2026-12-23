#!/bin/bash
# usage: run.sh name module "constants" "invariants"
cd "$(dirname "$0")"
printf 'SPECIFICATION Spec\nCHECK_DEADLOCK FALSE\n' > $1.cfg
printf 'CONSTANT %s\n' "${@:4}" >> $1.cfg
printf 'INVARIANTS %s\n' "$3" >> $1.cfg
java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 1 -metadir ./states/$1 -config $1.cfg $2.tla > $1.out 2>&1
echo "$1: exit $? | $(grep -E 'is violated|No error has been|Error:.*(rror|arse)' $1.out | head -2 | tr '\n' ' ')| $(grep -E 'distinct states found' $1.out | tail -1)"
