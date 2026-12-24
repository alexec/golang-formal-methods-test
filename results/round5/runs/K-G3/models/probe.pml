/* Service, restartPolicy Always. Process may crash; the probe goroutine of the
   run lives until ctx is cancelled. run.go:476-496, 510-518, 554-575.
   Property: a service that is down is eventually started again. */
mtype = { starting, running, failed, cancelled };
mtype phase = starting; bool ctxDone, exited, restarted, finished;
active proctype process() {
  if :: ctxDone :: skip fi;       /* killed by ctx, or crashes */
  exited = true
}
active proctype probe() {
  if
  :: true -> phase = failed; ctxDone = true   /* threshold reached: 479-480 / 491-492 */
  :: true -> skip                             /* never reaches the threshold */
  fi
}
active proctype task() {
  exited;
  if
  :: ctxDone -> phase = cancelled; goto done  /* 556-558 */
  :: else
  fi;
  phase = failed;                             /* 562 */
  if                                          /* restart(), 511-516 */
  :: ctxDone -> skip
  :: ctxDone = true; restarted = true
  fi;
done: finished = true; assert(restarted)
}
