#define CFG job[0]=0;svc[0]=1;ports[0]=1; policy[0]=Always;flap[0]=1;par[1*N+0]=1;exitb[1]=1; policy[1]=OnFailure;req[0]=1;
/* Model of internal/run.go RunSubgraph (230-587), dispatch.go, phase.go, probe.go.
 * One Run process = one goroutine started at run.go:397.  Scenario = -DCFG=<inline body>. */
#ifndef N
#define N 2
#endif
#ifndef R
#define R 4
#endif
#define QSZ 8
mtype:ph = {pending,waiting,starting,running,stalled,succeeded,failed,cancelled,skipped};
mtype:ev = {POISON, START, CHILD};
mtype:pol = {Never, Always, OnFailure};
/* ---- configuration ---- */
bool par[N*N];               /* par[c*N+p] */
bool job[N];                 /* GetType()==Job */
bool svc[N];                 /* GetType()==Service (both false: type "service"/"job" in lower case) */
mtype:pol policy[N];
bool ports[N]; bool rprobe[N]; bool lprobe[N]; bool req[N]; bool sem[N]; bool targ[N];
byte failb[N]; byte exitb[N]; /* budget of non-zero / zero exits; service w/o budget runs on */
byte watchb[N];              /* file changes the user makes */
byte rfail[N]; byte flap[N]; bool lfail[N]; bool stall[N]; bool logbad[N];
bool intr;                   /* Ctrl-C allowed */
/* ---- engine state ---- */
mtype:ph phase[N];
bool stFromStarting[N];
byte gen[N], runs[N]; bool rec[N]; byte seen[N*N];
bool lk[N]; bool cx[N*R]; bool gctx, completed; byte wg; byte seats = 1;
bool overflow, kitdone, started;
chan events = [QSZ] of {mtype:ev, byte};
/* ---- ghosts ---- */
bool okTarget[N]; bool svcwant[N];
bool alive[N];      /* the OS process of the task exists */
bool isready[N];    /* the process passed its readiness check */
bool okexit[N];     /* the last process exited with 0 */
bool everfail[N];   /* last run of the task failed for real (exit code or probe) */
byte nstart[N];     /* processes started */
bool interrupted; bool result;
bool dirty[N];      /* a file changed or a parent finished again after the process start */
#define DONE(n,r) (gctx || cx[(n)*R+(r)])
#define set(n,p) phase[n]=p; events!POISON,0
#define BLK(p) (!( ((phase[p]==running||phase[p]==stalled) && !job[p]) || phase[p]==succeeded || phase[p]==skipped))
inline queueChildren(n) {
#ifndef FIXGEN
  gen[n]++;
#endif
  c=0;
  do :: c<N -> if :: par[c*N+n] -> events!CHILD,c :: else fi; c++ :: else -> break od; c=0
}
proctype Live(byte n; byte r) {
  if :: alive[n] && !DONE(n,r) -> 
end1: set(n,failed); everfail[n]=1; cx[n*R+r]=1
  :: DONE(n,r)
  fi
}
proctype Ready(byte n; byte r) {
  byte c;
  do
  :: DONE(n,r) -> break
  :: alive[n] && !DONE(n,r) && rfail[n]==0 ->
      isready[n]=1;             /* the dial succeeded */
#ifdef STALEPROBE
      skip;                     /* callback may run any time later (probe.go:27-54) */
#endif
#ifdef P_STALE
      assert(alive[n]);         /* must not report "running" for a dead process */
#endif
end1: set(n,running); queueChildren(n);
      if :: flap[n]>0 -> flap[n]--   /* one failed probe, then success again: successes==1 */
         :: DONE(n,r) -> break fi
  :: alive[n] && !DONE(n,r) && rfail[n]>0 -> rfail[n]--;
end2: set(n,failed); everfail[n]=1; cx[n*R+r]=1; break
  od
}
proctype Run(byte n; byte r) {
  byte c; bool err; bool sm;
  atomic { !lk[n] -> lk[n]=1 }
  if :: DONE(n,r) -> goto out :: else fi;
  set(n,waiting);
  if :: targ[n] && okTarget[n] -> set(n,skipped); queueChildren(n); goto out :: else fi;
  if :: sem[n] ->
        if :: atomic { seats>0 -> seats--; sm=1 }
           :: DONE(n,r) -> set(n,failed); goto out fi
     :: else fi;
  if :: lprobe[n] && lfail[n] -> run Live(n,r) :: else fi;
  if :: (ports[n]||rprobe[n]) -> run Ready(n,r) :: else fi;
  if :: svc[n] -> if :: ports[n] -> set(n,starting)
                     :: else -> set(n,running); queueChildren(n) fi
     :: else -> set(n,running) fi;
  if :: logbad[n] -> set(n,failed); everfail[n]=1; goto out :: else fi;
  atomic {
    /* process start; every dependency must have been satisfied */
    c=0;
#ifdef P_ORDER
    do :: c<N -> if :: par[n*N+c] -> assert( (svcwant[c] -> ((ports[c]||rprobe[c]) -> isready[c] : alive[c]) : okexit[c]) ) :: else fi; c++
       :: else -> break od; c=0;
#endif
    nstart[n]++; dirty[n]=0; isready[n]=0; okexit[n]=0; alive[n]=1;
#ifdef P_ONCE
    assert(nstart[n]<=1);
#endif
  }
  if :: DONE(n,r) -> err=1
     :: failb[n]>0 -> atomic{ failb[n]--; err=1; everfail[n]=1; okTarget[n]=targ[n] }
     :: failb[n]==0 && exitb[n]>0 -> atomic{ exitb[n]--; err=0; okexit[n]=1; everfail[n]=0; okTarget[n]=targ[n] } fi;
  alive[n]=0;
  if :: DONE(n,r) -> set(n,cancelled); goto out :: else fi;
#ifdef FIXGEN
  if :: err -> set(n,failed) :: else -> atomic { gen[n]++; phase[n]=succeeded }; events!POISON,0 fi;
#else
  if :: err -> set(n,failed) :: else -> set(n,succeeded) fi;
#endif
  /* the hook would run here */
  if :: (err && policy[n]!=Never) || (!err && policy[n]==Always) ->
        if :: DONE(n,r) :: !DONE(n,r) -> cx[n*R+r]=1; events!START,n fi
     :: else fi;
  if :: err -> skip :: else -> queueChildren(n) fi;
out:
  if :: sm -> seats++ :: else fi;
  lk[n]=0; wg--;
end3: events!POISON,0;
  cx[n*R+r]=1
}
proctype User(byte n) { do :: watchb[n]>0 && nstart[n]>0 && !gctx -> atomic{ watchb[n]--; dirty[n]=1};
end1: events!START,n :: watchb[n]==0 -> break :: gctx -> break od }
proctype Stall(byte n) { /* time.AfterFunc(stalledTimeout), markStalled */
  if :: atomic{ (phase[n]==starting||phase[n]==running) -> stFromStarting[n]=(phase[n]==starting); phase[n]=stalled } :: gctx fi }
proctype Int() { if :: atomic{ started && !gctx -> interrupted=1; gctx=1 } :: gctx fi }

inline evaluate() {
  remaining=0; pend=0; i=0;
  do :: i<N ->
     if :: phase[i]==failed && policy[i]==Never -> gctx=1; if :: req[i] -> remaining++; pend++ :: else fi
        :: else ->
          comp = (phase[i]==succeeded||phase[i]==skipped||((phase[i]==running||phase[i]==stalled)&&svc[i]));
          if :: req[i] && !comp -> remaining++; pend++
             :: req[i] && comp && policy[i]==Always -> pend++
             :: else fi
     fi; i++
  :: else -> break od; i=0;
  if :: pend==0 -> completed=1; gctx=1 :: else fi
}
init {
  byte t,i,remaining,pend; bool comp,blocked,fresh; mtype:ev e; bool fails;
  atomic { i=0; do :: i<N -> phase[i]=pending; policy[i]=Never; job[i]=1; req[i]=1; i++ :: else -> break od; i=0 }
  CFG
  i=0; do :: i<N -> svcwant[i]=ports[i]||rprobe[i]||lprobe[i]||svc[i];
     fresh=1; t=0; do :: t<N -> if :: par[i*N+t] -> fresh=0 :: else fi; t++ :: else -> break od;
     if :: fresh -> events!START,i :: else fi;
     if :: watchb[i] -> run User(i) :: else fi; if :: stall[i] -> run Stall(i) :: else fi; i++
  :: else -> break od; i=0;
  if :: intr -> run Int() :: else fi; started=1;
  do
  :: gctx -> break
  :: events?e,t ->
    if
    :: e==POISON -> evaluate()
    :: else ->
      blocked=0; i=0;
      do :: i<N -> if :: par[t*N+i] && BLK(i) -> blocked=1 :: else fi; i++ :: else -> break od; i=0;
      if :: blocked -> goto next :: else fi;
      if :: e==CHILD -> fresh=!rec[t];
            do :: i<N -> if :: par[t*N+i] && gen[i]>seen[t*N+i] -> fresh=1 :: else fi; i++ :: else -> break od; i=0;
            if :: !fresh -> goto next :: else fi
         :: else fi;
      rec[t]=1; do :: i<N -> seen[t*N+i]=gen[i]; i++ :: else -> break od; i=0;
      if :: phase[t]==waiting||phase[t]==starting ->
#ifdef P_LOST
            assert(!dirty[t]);
#endif
            goto next
         :: else fi;
      if :: runs[t]>0 -> cx[t*R+runs[t]-1]=1 :: else fi;
      if :: runs[t]>=R -> overflow=1; gctx=1 :: else -> wg++; run Run(t,runs[t]); runs[t]++ fi
    fi;
next: skip
  :: timeout -> /* kit is idle for ever: only healthy services may explain that */
#ifndef NO_IDLE
     i=0; do :: i<N -> 
        assert(!(nstart[i]>0 && !alive[i] && policy[i]==Always));
        assert(!(everfail[i] && !alive[i]));
#ifdef P_ROOT
        assert(nstart[i]>0);
#endif
#ifdef P_STARVE
        t=0; do :: t<N -> assert(!(par[i*N+t] && gen[t]>0 && nstart[i]==0)); t++ :: else -> break od; t=0;
#endif
        i++ :: else -> break od;
#endif
     goto fin
  od;
  /* shutdown: drain and wait, run.go:232-279 */
  do :: events?e,t :: wg==0 -> break od;
  atomic { i=0; fails=0; do :: i<N -> if :: phase[i]==failed -> fails=1 :: else fi; i++ :: else -> break od; i=0 }
  result=fails; kitdone=1;
  if :: !overflow ->
#ifdef P_RESULT
     do :: i<N -> assert(!(everfail[i] && policy[i]==Never && !fails)); i++ :: else -> break od; i=0;
     t=0; do :: i<N -> t=t+everfail[i]; i++ :: else -> break od; i=0;
     assert(!(fails && t==0));   /* a failure is reported only if there was one */
#endif
#ifdef P_KEEP
     do :: i<N -> assert(!(completed && svc[i] && req[i])); i++ :: else -> break od; i=0;
#endif
#ifdef P_COMPLETE
     do :: i<N -> assert(!(completed && !fails && req[i] && !(okexit[i]||svcwant[i]||targ[i]))); 
                  assert(!(completed && !fails && dirty[i])); i++ :: else -> break od; i=0;
#endif
     skip
  :: else fi;
fin: gctx=1;
end: do :: events?e,t od   /* let leftover goroutines finish */
}
