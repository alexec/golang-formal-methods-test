/* Specification of the workflow engine as a trace acceptor.
 *
 * data.h (generated) holds, for every scenario, the workflow that was run and
 * the events that the real code produced. SPIN picks a scenario, replays its
 * events, and each event must be allowed by the abstract engine state below.
 * One more choice checks the recorded values against the expected values.
 */
c_decl {
\#include "data.h"
};

#define MAXT 24
#define bit_(i) (1 << (i))
#define has(m,i) (((m) >> (i)) & 1)

/* event kinds, same order as in the harness */
#define START   0  /* the process of task t started */
#define END     1  /* the process of task t is about to exit with code v */
#define LISTEN  2  /* the readiness port of t was opened */
#define READYQ  3  /* a readiness probe of t was answered, v=1: healthy */
#define LIVEQ   4  /* a liveness probe of t was answered, v=1: healthy */
#define DEAD    5  /* the process of t was gone although it did not exit itself */
#define WATCH   6  /* a watched file of t was changed */
#define TERM    7  /* a child process of t got SIGTERM */
#define OVERLAP 8  /* the previous process of t was alive when t started */
#define CANCEL  9  /* the caller cancelled the context */
#define RETURN 10  /* RunSubgraph returned, v=1: with an error */
#define TIMEOUT 11 /* something that has to happen did not happen */
#define CRASH  12  /* the engine crashed */
#define ALIVE  13  /* the process of t was alive after RETURN */

int S = -1;             /* the scenario; -1: the recorded values */
int pc, op, t, v, ms, i, j, k;
int live, up, dirty, again, failed, ended, closure, watched, sat;
bool cancelled, returned, started, bad, chg;
int graphHook = -1;
int hookDue[MAXT];
int lastEnd[MAXT];
byte okRow[MAXT], badRow[MAXT], liveBad[MAXT];
int n, q, stopAt;


/* the check itself: a violated check is an assertion violation in SPIN */
#define check(cond, why) if :: (cond) :: else -> c_code { printf("VIOLATION scenario %s, event %d: %s\n", SNAME[now.S], now.pc, why); }; bad = true; assert(false) fi

/* sat = tasks that do not block their children. A skipped task and a service
 * without a probe let their children start as soon as they may run. Tasks are
 * numbered in dependency order. */
inline satisfied() {
  sat = 0; i = 0;
  do
  :: i >= c_expr { NT[now.S] } -> break
  :: else ->
     if
     :: has(up, i) -> sat = sat | bit_(i)
     :: else ->
        if
        :: c_expr { TRANSP[now.S][now.i] && (DEPS[now.S][now.i] & ~now.sat) == 0 } -> sat = sat | bit_(i)
        :: else
        fi
     fi;
     i++
  od
}

/* the tasks that task t lets start (again), through transparent tasks */
inline wakeChildren() {
  i = 0; k = bit_(t);
  do
  :: i >= c_expr { NT[now.S] } -> break
  :: else ->
     if
     :: c_expr { (DEPS[now.S][now.i] & now.k) != 0 } ->
          dirty = dirty | bit_(i);
          if
          :: c_expr { TRANSP[now.S][now.i] } -> k = k | bit_(i)
          :: else
          fi
     :: else
     fi;
     i++
  od
}

inline closureOfRequest() {
  closure = c_expr { REQ[now.S] };
  chg = true;
  do
  :: !chg -> break
  :: else ->
     chg = false; i = 0;
     do
     :: i >= c_expr { NT[now.S] } -> break
     :: else ->
        if
        :: has(closure, i) && c_expr { (DEPS[now.S][now.i] & ~now.closure) != 0 } ->
             closure = closure | c_expr { DEPS[now.S][now.i] };
             chg = true
        :: else
        fi;
        i++
     od
  od
}

inline onStart() {
  check(!returned, "a process started after RunSubgraph returned");
  check(c_expr { INVALID[now.S] } == 0, "an invalid workflow ran a task");
  started = true;
  if
  :: c_expr { KIND[now.S][now.t] } == 2 ->            /* a hook */
     live = live | bit_(t);
     if
     :: t == c_expr { GOK[now.S] } || t == c_expr { GBAD[now.S] } ->
          check(graphHook == -1, "a second graph hook ran");
          graphHook = t
     :: else ->
          check(hookDue[t] > 0, "a task hook ran without its cause");
          hookDue[t]--
     fi
  :: else ->
     check(graphHook == -1, "a task ran after the graph hook");
     check(has(closure, t), "a task ran that was not requested");
     check(c_expr { !((SKIP[now.S] >> now.t) & 1) }, "a skipped task ran");
     satisfied();
     check(c_expr { (DEPS[now.S][now.t] & ~now.sat) == 0 }, "a task ran before its dependencies let it");
     check(has(dirty, t) || has(again, t) || has(watched, t), "a task ran again without a cause");
     check(!has(live, t) || has(dirty, t) || has(watched, t), "a task ran twice at the same time");
     if
     :: has(again, t) && !has(dirty, t) && !has(watched, t) ->
          check(ms - lastEnd[t] >= 2000, "a task restarted without a delay")
     :: else
     fi;
     /* mutex and semaphore */
     i = 0; n = 0; k = 0;
     do
     :: i >= c_expr { NT[now.S] } -> break
     :: else ->
        if
        :: i != t && has(live, i) ->
           if
           :: c_expr { MUT[now.S][now.t] && MUT[now.S][now.i] == MUT[now.S][now.t] } -> k++
           :: else
           fi;
           if
           :: c_expr { SEM[now.S][now.t] && SEM[now.S][now.i] == SEM[now.S][now.t] } -> n++
           :: else
           fi
        :: else
        fi;
        i++
     od;
     check(k == 0, "two tasks held one mutex");
     check(c_expr { !SEM[now.S][now.t] } || n < c_expr { SEATS[now.S][now.t] }, "too many tasks held a semaphore");
     live = live | bit_(t);
     dirty = dirty & ~bit_(t);
     again = again & ~bit_(t);
     watched = watched & ~bit_(t);
     failed = failed & ~bit_(t);
     ended = ended & ~bit_(t);
     up = up & ~bit_(t);
     okRow[t] = 0; badRow[t] = 0; liveBad[t] = 0
  fi
}

inline onEnd() {
  if
  :: c_expr { KIND[now.S][now.t] } == 2 -> live = live & ~bit_(t)
  :: else ->
     check(has(live, t), "a task ended that did not run");
     live = live & ~bit_(t);
     ended = ended | bit_(t);
     lastEnd[t] = ms;
     if
     :: v == 0 ->
          up = up | bit_(t);
          wakeChildren();
          if :: c_expr { TOK[now.S][now.t] } >= 0 -> i = c_expr { TOK[now.S][now.t] }; hookDue[i]++ :: else fi
     :: else ->
          failed = failed | bit_(t);
          if :: c_expr { TBAD[now.S][now.t] } >= 0 -> i = c_expr { TBAD[now.S][now.t] }; hookDue[i]++ :: else fi
     fi;
     if
     :: c_expr { POLICY[now.S][now.t] } == 2 || (v != 0 && c_expr { POLICY[now.S][now.t] } == 1) -> again = again | bit_(t);
          if :: c_expr { TRANSP[now.S][now.t] } -> wakeChildren() :: else fi
     :: else
     fi
  fi
}

inline onReadyProbe() {
  check(has(live, t), "a probe ran for a stopped task");
  if
  :: v == 1 -> okRow[t]++; badRow[t] = 0
  :: else -> badRow[t]++; okRow[t] = 0
  fi;
  if
  :: okRow[t] == c_expr { NOK[now.S][now.t] } -> up = up | bit_(t); wakeChildren()
  :: else
  fi
}

inline onReturn() {
  check(!returned, "returned twice");
  returned = true;
  if
  :: c_expr { INVALID[now.S] } == 1 -> check(v == 1, "an invalid workflow was accepted")
  :: else ->
     /* The caller may stop the engine just before it sees that a task ended, or
      * just when it starts a task again. Then both results are right. */
     n = 0; i = 0;
     do
     :: i >= c_expr { NT[now.S] } || !cancelled -> break
     :: else ->
        if
        :: lastEnd[i] > 0 && (stopAt - lastEnd[i] < 1500 || (has(again, i) && stopAt - lastEnd[i] > 2800)) -> n = 1
        :: else
        fi;
        i++
     od;
     check(n == 1 || (v == 1) == (failed != 0), "the result does not match the failed tasks");
     i = 0;
     do
     :: i >= c_expr { NT[now.S] } -> break
     :: else ->
        check(!has(live, i) || c_expr { KIND[now.S][now.i] } != 2, "a hook was cut off");
        i++
     od;
     i = 0;
     if
     :: !cancelled ->
        /* why did it stop: a final failure, or everything requested is done */
        n = 0; k = 1;
        do
        :: i >= c_expr { NT[now.S] } -> break
        :: else ->
           if
           :: has(failed, i) && c_expr { POLICY[now.S][now.i] } == 0 -> n = 1
           :: else
           fi;
           if
           :: c_expr { (REQ[now.S] >> now.i) & 1 } ->
              if
              :: c_expr { POLICY[now.S][now.i] } == 2 -> k = 0
              :: (!has(ended, i) || has(failed, i)) && c_expr { POLICY[now.S][now.i] != 2 && KIND[now.S][now.i] == 0 && !NOPROC[now.S][now.i] && !((SKIP[now.S] >> now.i) & 1) } -> k = 0
              :: else
              fi
           :: else
           fi;
           check(hookDue[i] == 0, "a task hook did not run");
           i++
        od;
        check(n == 1 || k == 1, "returned before the requested tasks were done")
     :: else
     fi;
     if
     :: v == 1 -> check(graphHook == c_expr { GBAD[now.S] }, "wrong graph hook after a failure")
     :: v == 0 && !cancelled -> check(graphHook == c_expr { GOK[now.S] }, "wrong graph hook after success")
     :: else -> check(graphHook == -1, "a graph hook ran after an interrupt")
     fi
  fi
}

inline replay() {
  c_code { now.op = EV[OFF[now.S]+now.pc][0]; now.t = EV[OFF[now.S]+now.pc][1];
           now.v = EV[OFF[now.S]+now.pc][2]; now.ms = EV[OFF[now.S]+now.pc][3]; };
  if
  :: op == START  -> onStart()
  :: op == END    -> onEnd()
  :: op == LISTEN -> up = up | bit_(t); wakeChildren()
  :: op == READYQ -> onReadyProbe()
  :: op == LIVEQ  ->
       check(has(live, t), "a probe ran for a stopped task");
       if :: v == 1 -> liveBad[t] = 0 :: else -> liveBad[t]++ fi
  :: op == DEAD   ->
       check(cancelled || has(watched, t)
             || (c_expr { NBAD[now.S][now.t] } > 0 && badRow[t] >= c_expr { NBAD[now.S][now.t] })
             || (c_expr { NLIVE[now.S][now.t] } > 0 && liveBad[t] >= c_expr { NLIVE[now.S][now.t] }),
             "a task was stopped without a cause");
       live = live & ~bit_(t)
  :: op == WATCH  -> watched = watched | bit_(t);
       if :: c_expr { TRANSP[now.S][now.t] } -> wakeChildren() :: else fi
  :: op == TERM   -> skip
  :: op == OVERLAP -> check(false, "two processes of one task at the same time")
  :: op == CANCEL -> cancelled = true; stopAt = ms
  :: op == RETURN -> onReturn()
  :: op == TIMEOUT -> check(false, "a required step did not happen in time")
  :: op == CRASH  -> check(false, "the engine crashed")
  :: op == ALIVE  -> check(false, "a task process was alive after the return")
  fi
}

active proctype spec() {
  i = 0;
  do                             /* an unconstrained choice of the scenario */
  :: i < c_expr { NS } -> i++
  :: break
  od;
  if :: i == c_expr { NS } -> goto values :: else fi;
  atomic {
    S = i;
    closureOfRequest();
    dirty = closure;             /* each task may run once */
    failed = c_expr { BROKEN[now.S] };  /* commands that do not exist */
    pc = 0
  };
  do
  :: atomic { !bad && pc < c_expr { LEN[now.S] } -> replay(); pc++ }
  :: atomic { !bad && pc >= c_expr { LEN[now.S] } ->
       check(returned || c_expr { NORUN[now.S] }, "RunSubgraph did not return");
       if
       :: c_expr { INVALID[now.S] } == 0 -> check(started || c_expr { NOSTART[now.S] }, "no task ran")
       :: else
       fi;
       c_code { printf("ACCEPTED %s\n", SNAME[now.S]); };
       break }
  :: bad -> break
  od;
  goto done;

/* recorded values: equal strings have equal numbers in data.h */
values:
  do
  :: atomic { q < c_expr { NOBS } ->
       if
       :: c_expr { GOT[now.q] == WANT[now.q] }
       :: else ->
            c_code { printf("VIOLATION value %s\n  got:  %s\n  want: %s\n", ONAME[now.q], GOTS[now.q], WANTS[now.q]); };
            assert(false)
       fi;
       q++ }
  :: else -> break
  od;
  c_code { printf("VALUES-DONE\n"); };
done: skip
}
