---- MODULE Blip ----
\* probe.go:45-57 + run.go:465-468, defaults: successThreshold 1, failureThreshold 20 (never reached here).
EXTENDS Naturals
CONSTANT Fixed   \* Fixed: callback(true) only on a not-ready -> ready transition
VARIABLES succ, fail, ready, gen, n
vars == <<succ, fail, ready, gen, n>>
Init == succ=0 /\ fail=0 /\ ready=FALSE /\ gen=0 /\ n=0
Ok == n<4 /\ n'=n+1 /\ fail'=0 /\ succ'=succ+1
      /\ IF succ+1=1 /\ ~(Fixed /\ ready) THEN ready'=TRUE /\ gen'=gen+1 ELSE UNCHANGED <<ready,gen>>
Bad == n<4 /\ n'=n+1 /\ succ'=0 /\ fail'=fail+1 /\ UNCHANGED <<ready,gen>>
Next == Ok \/ Bad
Spec == Init /\ [][Next]_vars
ChildrenQueuedOnce == gen <= 1
====
