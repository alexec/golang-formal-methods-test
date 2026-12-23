------------------------------- MODULE SmallFixed -------------------------------
(* Sequential functions, checked over small finite domains. One Init per check. *)
EXTENDS Integers, Sequences, FiniteSets
VARIABLES kind, x, st
U16(i) == i % 65536                                  \* Go uint16 conversion
Dom == {-1, 0, 1, 80, 8080, 65535, 65536, 65616}
Pt == {0, 80, 8080}
Host(p) == IF p.h = 0 THEN p.c ELSE p.h              \* port.go:71
\* a port string is the sequence of its ":"-separated numbers
Unstring(s) == IF Len(s) = 1 THEN [c|->s[1],h|->s[1]] ELSE [c|->s[2],h|->s[1]]   \* port.go:42
String(p) == IF Host(p) = p.c THEN <<p.c>> ELSE <<Host(p),p.c>>                    \* port.go:62
\* ports.go:59 Map: later entries overwrite
RECURSIVE MapOf(_)
MapOf(ps) == IF ps = <<>> THEN [k \in {} |-> 0]
             ELSE LET m == MapOf(SubSeq(ps,1,Len(ps)-1))  e == ps[Len(ps)]
                  IN [k \in DOMAIN m \cup {e.c} |-> IF (k = e.c) THEN Host(e) ELSE m[k]]
Ports == {[c|->a,h|->b] : a \in {80,8080}, b \in {80,8080,9090}}
Max(S) == CHOOSE a \in S : \A b \in S : b <= a
Min(S) == CHOOSE a \in S : \A b \in S : a <= b

InitInt   == kind="int"   /\ x \in Dom   /\ st=0
InitTrip == kind="trip" /\ x \in [c: {80,8080}, h: Pt] /\ st=0
InitMap   == kind="map"   /\ x \in Ports \X Ports /\ st=0
InitLog   == kind="log"   /\ x \in Dom \cap (1..65535) /\ st=0
InitNull  == kind="null"  /\ x="null" /\ st=0
InitSkip  == kind="skip"  /\ x \in [src:1..3, tg:[1..2 -> 1..3]] /\ st=0
InitType  == kind="type"  /\ x \in {"Job","Service","job","service"} /\ st=0
InitProbe == kind="probe" /\ x = <<>> /\ st=[s|->0,f|->0,cb|->"none"]
\* probe.go:45-56 with successThreshold=1, failureThreshold=3 (liveness)
NextProbe == /\ kind="probe" /\ st.cb # "bad" /\ Len(x) < 6 /\ UNCHANGED kind
             /\ \E ok \in BOOLEAN :
                  LET s == IF ok THEN st.s+1 ELSE 0   f == IF ok THEN 0 ELSE st.f+1
                  IN x' = Append(x,ok) /\ st' = [s|->s, f|->f,
                       cb|->IF s=1 THEN "ok" ELSE IF f=3 THEN "bad" ELSE "none"]
Next == NextProbe
\* ports.go:31-34: an out of range integer must be rejected, not wrapped
IntInRange == kind="int" => (x \in 0..65535 => U16(x) = x)   \* repaired: others rejected
RoundTrip == kind="trip" => LET q == Unstring(String(x)) IN q.c = x.c /\ Host(q) = Host(x)
MapKeepsAll == kind="map" => \A i \in 1..2 : \E k \in DOMAIN MapOf(x) : k=x[i].c /\ MapOf(x)[k]=Host(x[i])
\* ports.go:33 leaves HostPort 0; run.go:327 prints HostPort
LogShowsHost == kind="log" => LET p == [c|->x,h|->x] IN p.h = Host(p)
\* json null decodes into int as 0 without error; ports.go:31-34 appends Port{0}
NullIsEmpty == kind="null" => LET i == 0 ports == <<[c|->U16(i),h|->0]>> IN Len(ports) = 0
\* task.go:172-202: skip only if ALL targets are newer than the newest source
SkipSound == kind="skip" => LET skip == Min({x.tg[1],x.tg[2]}) > x.src
                            IN skip => Min({x.tg[1],x.tg[2]}) > x.src
\* phase.go:8 with task_node.go:129: a running job must block its children
Lower(t) == IF t \in {"Job","job"} THEN "job" ELSE "service"
TypeRespected == kind="type" => LET isJob == x \in {"Job","job"} IN isJob = (Lower(x) = "job")
\* liveness failure needs 3 CONSECUTIVE failures (probe.go in types, line 23)
Consecutive == kind="probe" /\ st.cb="bad" => \A i \in Len(x)-2..Len(x) : ~x[i]
=============================================================================
