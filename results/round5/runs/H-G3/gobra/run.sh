#!/bin/bash
# usage: run.sh [--overflow] pkg...   verifies pkg/pkg.go
cd /home/user/w-9f6e83ae/gobra; export PATH=/opt/vb3-tools/bin:$PATH
O=; [ "$1" = --overflow ] && { O=--overflow; shift; }
for p in "$@"; do echo "##### $p $O"; gobra -g out $O -i $p/$p.go 2>&1 | grep -v '^$' | grep -vE 'Picked up|Copyright|Writing report|Gobra 0.1|Verifying pack' | cut -c1-300 | tee out/$p$O.log; done; date
