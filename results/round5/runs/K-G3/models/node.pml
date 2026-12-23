/* One Job node (restartPolicy Never) with a semaphore, two start events
   (e.g. watcher events) and no process failure. run.go:380-392 against 397-482.
   SEMA=1: sema.Acquire(ctx) of a cancelled ctx sets "failed" (run.go:466-468). */
mtype = { pending, waiting, running, succeeded, failed, cancelled };
mtype phase = pending;
bool cancelledRun[3]; byte cur; bool lock; bool exitFailed;
chan pill = [8] of { bit };
proctype task(byte r) {
  atomic { !lock -> lock = true }                 /* 400 */
  if
  :: cancelledRun[r] -> goto out                   /* 410 */
  :: else
  fi;
  phase = waiting;                                 /* 433 */
  if                                               /* 466 */
  :: cancelledRun[r] -> phase = failed; pill!1; goto out
  :: else
  fi;
  phase = running;
  if
  :: cancelledRun[r] -> phase = cancelled
  :: else -> phase = succeeded
  fi;
  out: lock = false; pill!1
}
active proctype main() {
  byte ev = 0;
  do
  :: ev < 2 ->
     ev++;
     if
     :: phase == waiting -> skip                   /* 381 */
     :: else -> if :: cur > 0 -> cancelledRun[cur] = true :: else fi;
        cur++; run task(cur)
     fi
  :: pill ? _ -> assert(phase != failed)           /* 295: exits kit */
  :: timeout -> break
  od;
  assert(phase == succeeded)                       /* last event got a complete run */
}
