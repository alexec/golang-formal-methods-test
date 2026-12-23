/* run.go:152-188: one debounce timer for all files; IsTarget is tested only in the callback */
mtype={none,src,tgt}; mtype timer=none; bool rerun, saved;
chan ev=[2] of {mtype};
active proctype User() { atomic{ ev!src; saved=1 } }
active proctype Build() { ev!tgt }
active proctype Watch() { mtype e; end: do :: ev?e -> timer=e
   :: atomic{ timer!=none && empty(ev) -> if :: timer==src -> rerun=1 :: else fi; timer=none } od }
active proctype Check() { timeout -> assert(!saved || rerun) }
