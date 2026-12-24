#!/bin/sh
cd "$(dirname "$0")"
for p in Int:IntInRange Trip:RoundTrip Map:MapKeepsAll Log:LogShowsHost Null:NullIsEmpty Skip:SkipSound Type:TypeRespected Probe:Consecutive; do
 k=${p%%:*}; i=${p##*:}
 printf 'INIT Init%s\nNEXT Next\nINVARIANT %s\nCHECK_DEADLOCK FALSE\n' $k $i > Small$k.cfg
 java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -metadir states/Small$k -config Small$k.cfg Small.tla > Small$k.out 2>&1
 echo "== $k: $(grep -E 'is violated|violated by|No error has been found|rror:' Small$k.out | head -1)"
 grep -E '^/\\ x =|^x =' Small$k.out | tail -1
done
