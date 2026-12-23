#!/bin/sh
# Run every scenario as written (expect violation) and with the named repair (expect none).
cd "$(dirname "$0")"
T='{"A","B","C"}'; P='[A|-><<>>,B|-><<>>,C|-><<"A","B">>]'; C='[A|-><<"C">>,B|-><<"C">>,C|-><<>>]'
all(){ echo "[t \\in cT |-> $1]"; }
F=$(all FALSE); Z=$(all 0); OK=$(all '{"ok"}'); J=$(all '"job"'); N=$(all '"Never"')
ONE='{"S"}'; P1='[S|-><<>>]'; C1='[S|-><<>>]'
sc(){ # name fix inv  rest...
  name=$1; fix=$2; inv=$3; shift 3
  for v in Bug Fixed; do
    f="{}"; [ $name = Gen ] && f='{"blocked"}' && fix='{"blocked","gen"}'; [ $v = Fixed ] && f="$fix"
    sh gen.sh $name$v "$@" "$f" "$inv"
    java -XX:+UseParallelGC -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC -workers 4 -metadir states/$name$v -config $name$v.cfg $name$v.tla > $name$v.out 2>&1
    echo "$name$v: $(grep -E 'is violated|No error has been found|rror:' $name$v.out | head -1) $(grep 'distinct states' $name$v.out | tail -1)"
  done; }
# 1 blocked flag overwritten: A fails? no - A merely still running
sc Blk '{"blocked"}' NoBlockedStart "$T" "$P" "$C" "$J" "$N" "$F" "$F" "$F" "$F" "$OK" "$F" '{"C"}' 2 "$Z" "$Z" 0
# 2 double run through status/gen window (blocked repaired in both)
sc Gen '{"gen"}' SingleRun "$T" "$P" "$C" "$J" "$N" "$F" "$F" "$F" "$F" "$OK" "$F" '{"C"}' 2 "$Z" "$Z" 0
# 3 starting service that stalls unblocks child: A job, B service with ports
S3='[A|->"job",B|->"service",C|->"job"]'; PB='[A|->FALSE,B|->TRUE,C|->FALSE]'; POL='[A|->"Never",B|->"Always",C|->"Never"]'
O3='[A|->{"ok"},B|->{},C|->{"ok"}]'; ST='[A|->0,B|->1,C|->0]'
sc Stall '{"stall"}' NoUnreadyStart "$T" "$P" "$C" "$S3" "$POL" "$PB" "$PB" "$F" "$F" "$O3" "$F" '{"C"}' 2 "$Z" "$ST" 0
# 4 readiness probe without ports
D='{"S","C"}'; DP='[S|-><<>>,C|-><<"S">>]'; DC='[S|-><<"C">>,C|-><<>>]'
sc NoPorts '{"noports"}' NoUnreadyStart "$D" "$DP" "$DC" '[S|->"service",C|->"job"]' '[S|->"Always",C|->"Never"]' "$F" '[S|->TRUE,C|->FALSE]' "$F" "$F" '[S|->{},C|->{"ok"}]' "$F" '{"C"}' 2 "$Z" "$Z" 0
# 5 stale readiness callback
SV=$(all '"service"'); TR=$(all TRUE)
sc Stale '{"stale"}' "RunningIsReal NoFalseSuccess" "$ONE" "$P1" "$C1" "$SV" "$N" "$TR" "$TR" "$F" "$F" "$(all '{"fail"}')" "$F" '{"S"}' 2 "$Z" "$Z" 0
# 6 liveness failure -> cancelled, never restarted
sc Live '{"probecancel"}' NoHang "$ONE" "$P1" "$C1" "$SV" "$(all '"Always"')" "$TR" "$TR" "$TR" "$F" "$(all '{}')" "$F" '{"S"}' 2 "$Z" "$Z" 0
# 7 OnFailure
sc OnFail '{"onfailure"}' NoHang "$ONE" "$P1" "$C1" "$J" "$(all '"OnFailure"')" "$F" "$F" "$F" "$F" "$(all '{"fail","ok"}')" "$F" '{"S"}' 2 "$Z" "$Z" 0
# 8 log file error on an Always task
sc LogF '{"logfail"}' NoHang "$ONE" "$P1" "$C1" "$SV" "$(all '"Always"')" "$TR" "$TR" "$F" "$F" "$(all '{}')" "$TR" '{"S"}' 2 "$Z" "$Z" 0
# 9 semaphore wait cancelled by a re-run / 10 by an interrupt
E2='{"A","B"}'; EP='[A|-><<>>,B|-><<>>]'
sc SemaW '{"sema"}' NoSpuriousFailure "$E2" "$EP" "$EP" "$J" "$N" "$F" "$F" "$F" "$TR" "$OK" "$F" '{"A","B"}' 2 '[A|->0,B|->1]' "$Z" 0
sc SemaI '{"sema"}' NoSpuriousFailure "$E2" "$EP" "$EP" "$J" "$N" "$F" "$F" "$F" "$TR" "$OK" "$F" '{"A","B"}' 2 "$Z" "$Z" 1
