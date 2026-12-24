/* run.go main loop + dispatch.go, diamond a,b -> c. Each parent runs once.
   HOOK/ALWAYS gap is the window between setNodeStatus("succeeded") (run.go:564)
   and queueChildren/nextGen (run.go:580). FIX=1: gen++ and phase in one step. */
#ifndef FIX
#define FIX 0
#endif
bool succ[2]; byte gen[2]; byte seen[2]; bool ran; byte starts; byte handled;
chan events = [4] of { byte };
proctype parent(byte i) {
#if FIX
  atomic { succ[i] = true; gen[i]++ }
#else
  succ[i] = true;      /* 564 */
  gen[i]++;            /* 580 -> 436 */
#endif
  events ! 2           /* childEvent(c) */
}
active proctype main() {
  byte g0, g1;
  atomic { run parent(0); run parent(1) }
  do
  :: handled < 2 ->
     events ? 2; handled++;
     if
     :: !(succ[0] && succ[1]) -> skip    /* blocked: continue */
     :: else ->
        g0 = gen[0]; g1 = gen[1];
        if
        :: ran && g0 <= seen[0] && g1 <= seen[1] -> skip /* !fresh */
        :: else -> seen[0] = g0; seen[1] = g1; ran = true; starts++; assert(starts <= 1)
        fi
     fi
  :: handled == 2 -> assert(starts == 1); break
  od
}
