/* run.go:213-222, 529-537, task_node.go markStalled. Timer starts at kit start. T ticks = stalledTimeout. */
#define T 3
#ifndef START
#define START 2   /* the dependency finishes at this time */
#endif
byte now; byte ph; /* 0 pending 1 running 2 stalled */ bool armed=1; bool outp;
active proctype P() { byte startAt;
  do :: now==START && ph==0 -> ph=1; startAt=now
     :: armed && now>=T -> armed=0; if :: ph==1 -> assert(now-startAt>=T); ph=2 :: else fi
     :: !(now==START && ph==0) && !(armed && now>=T) && now<12 -> now++
     :: now==12 -> break od;
  assert(ph==2)  /* silent since START for more than T ticks: must be stalled */ }
