/* proc/kubernetes.go:242-248. Get returns NotFound, found, or (ctx cancelled) a context error. */
bool ctxDone, gone, returned;
active proctype Run() { do :: (gone && !ctxDone) -> break :: else -> skip /* Sleep(1s), Get again */ od; returned=1 }
active proctype Cluster() { if :: gone=1 :: skip fi /* a finalizer may delay deletion */ }
active proctype User() { ctxDone=1 }
ltl stops { [] (ctxDone -> <> returned) }
