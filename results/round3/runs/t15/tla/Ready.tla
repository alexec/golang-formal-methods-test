-------------------------------- MODULE Ready --------------------------------
\* Service with a readinessProbe. HasPorts=FALSE takes run.go:499-504.
\* The probe loop is probe.go:19-58, success threshold 1, failure threshold 3.
EXTENDS Naturals
CONSTANTS Fix, HasPorts, MaxProbes
VARIABLES up, succ, fail, n, released, state
vars == <<up,succ,fail,n,released,state>>
Init ==
        /\ up=FALSE /\ succ=0 /\ fail=0 /\ n=0 /\ state="starting"
        /\ released = IF HasPorts \/ Fix THEN 0 ELSE 1
Up == ~up /\ up'=TRUE /\ UNCHANGED <<succ,fail,n,released,state>>
\* ok may be FALSE when up: one transient probe error
Probe(ok) ==
   /\ n<MaxProbes /\ state#"failed" /\ (ok => up) /\ n'=n+1
   /\ succ'=(IF ok THEN succ+1 ELSE 0) /\ fail'=(IF ok THEN 0 ELSE fail+1)
   /\ IF succ'=1 /\ (~Fix \/ state#"ready") THEN released'=released+1 /\ state'="ready"
      ELSE /\ released'=released /\ state'=(IF fail'=3 THEN "failed" ELSE state)
   /\ UNCHANGED up
Next == Up \/ \E ok \in BOOLEAN: Probe(ok)
Spec == Init /\ [][Next]_vars
ReleasedOnlyWhenUp == released>0 => up
ReleasedOnce == released<=1
=============================================================================
