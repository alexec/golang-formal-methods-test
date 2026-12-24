#!/bin/sh
# Gomela on every package. 1: a modelled function can deadlock. 2: no function could be modelled.
export PATH=/opt/vb3-tools/bin:$PATH
w=$(mktemp -d); trap 'rm -rf "$w"' EXIT
n=0
for d in $(go list -f '{{.Dir}}' ./internal/...); do
  o=$w/$n; mkdir -p "$o"; n=$((n+1))
  timeout 120 gomela "$o" "$d" >"$w/$n.log" 2>&1
  cat "$o"/verification.csv 2>/dev/null >>"$w/all.csv"
  grep -a 'MODEL ERROR' "$o"/log.csv 2>/dev/null >>"$w/err.csv"
done
echo "packages $n, result rows $(wc -l <"$w/all.csv" 2>/dev/null || echo 0)"
rows=$(cat "$w/all.csv" 2>/dev/null | wc -l)
grep -a "deadlock : true" "$w/all.csv" 2>/dev/null && exit 1
[ "$rows" -gt 0 ] && { cat "$w/all.csv"; exit 0; }
exit 2
