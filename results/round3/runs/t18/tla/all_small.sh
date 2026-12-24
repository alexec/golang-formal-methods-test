#!/bin/bash
cd "$(dirname "$0")"
for n in K1 K1fix K2 K2fix H1 H1fix H2 H2b H2fix CS CSfix KD KDfix SS100 SS101 CPrintedOK CRangeOK CNullOK CSkipOK CLogOK CPeriodOK W1 W1fix W2 W2ctl; do ./run.sh $n 60; done
