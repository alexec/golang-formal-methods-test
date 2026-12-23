/* proc/host.go Run+stop, and os/exec CommandContext (Cancel = Process.Kill, exec.go:501). GRACE in ticks. */
#define GRACE 3
byte now; bool cancelled, leader=1, child=1, termSent, leaderKilled, runReturned, kitExit, newRun, stopDone; byte termAt, killAt;
active proctype Clock() { end: do :: now<GRACE+2 && (cancelled) && timeout -> now++ od }
active proctype Kit() { cancelled=1;
#ifdef RERUN
  runReturned -> newRun=1; assert(!child) /* node.mu is free: the new instance starts */
#else
  runReturned -> kitExit=1; assert(!child) /* main returns; stop() goroutine dies with it */
#endif
}
active proctype ExecWatchCtx() { cancelled ->
#ifndef FIXCANCEL
  atomic { leader -> leader=0; leaderKilled=1; killAt=now };
#ifdef P_GRACE
  assert(now >= GRACE)      /* SIGKILL only after the grace period */
#endif
#endif
}
active proctype CmdWait() { !leader -> runReturned=1 }  /* child redirected its output: no pipe to wait for */
active proctype Stop() { cancelled && !kitExit -> termSent=1; termAt=now;
  /* leader and child both need the grace period to stop cleanly; child ignores TERM */
  if :: now>=GRACE && !kitExit -> atomic{ leader=0; child=0 } :: kitExit fi }
