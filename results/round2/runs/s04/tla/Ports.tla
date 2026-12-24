------------------------------- MODULE Ports -------------------------------
(* types/ports.go, types/port.go, types/task.go:111, types/probe.go:91,
   run.go:321, proc/container.go createPorts.  JSON values are tagged records.
   uint16(i) is i % 65536; ParseUint(s,10,16) is <<min(v,65535), v>65535>>. *)
EXTENDS Integers, Sequences, TLC
CONSTANT Fix
Nums == {0, 1, 80, 8080, 9090, 65535, 65536, 70000}
Ints == Nums \cup {-1}
U16(i) == i % 65536
PU(v) == [v |-> IF v > 65535 THEN 65535 ELSE v, err |-> v > 65535]
Err == [ok |-> FALSE, ps |-> <<>>]
Ok(ps) == [ok |-> TRUE, ps |-> ps]
P(c, h) == [c |-> c, h |-> h]
\* Port.Unstring on split parts
Unstring(a) == IF Len(a) = 1 THEN IF PU(a[1]).err THEN Err ELSE Ok(<<P(a[1], a[1])>>)
               ELSE IF PU(a[1]).err \/ PU(a[2]).err THEN Err ELSE Ok(<<P(a[1], a[2])>>)
Inputs == [k : {"int"}, v : Ints] \cup {[k |-> "null", v |-> 0]}
     \cup [k : {"str"}, v : {<<a>> : a \in Nums} \cup {<<a, b>> : a \in Nums, b \in Nums}]
     \cup [k : {"objs"}, v : {<<P(8080, 9090), P(8080, 9091)>>, <<P(8080, 0)>>, <<P(8080, 0), P(3000, 0)>>}]
     \cup [k : {"listint"}, v : {8080}]
Parse(x) == CASE x.k = "int" -> IF "range" \in Fix /\ x.v \notin 0..65535 THEN Err ELSE Ok(<<P(U16(x.v), 0)>>)
              [] x.k = "null" -> IF "null" \in Fix THEN Ok(<<>>) ELSE Ok(<<P(0, 0)>>) \* Unmarshal(null,&i): nil error, i=0
              [] x.k = "str" -> Unstring(x.v)
              [] x.k = "objs" -> Ok(x.v)
              [] x.k = "listint" -> IF "listint" \in Fix THEN Ok(<<P(x.v, 0)>>) ELSE Err \* Port.UnmarshalJSON: number into string
Host(p) == IF p.h = 0 THEN p.c ELSE p.h
Logged(p) == IF "log" \in Fix THEN Host(p) ELSE p.h         \* run.go:321
ProbePort(ps) == IF "probe" \in Fix THEN Host(ps[1]) ELSE ps[1].c  \* task.go:111
Pairs(ps) == {<<ps[i].c, Host(ps[i])>> : i \in 1..Len(ps)}
\* Map() and createPorts(): last entry for a container port wins
Bound(ps) == IF "map" \in Fix THEN Pairs(ps)
             ELSE {<<ps[i].c, Host(ps[i])>> : i \in {j \in 1..Len(ps) : \A k \in (j+1)..Len(ps) : ps[k].c # ps[j].c}}
UrlPort(v) == PU(v).v                                       \* parsePort drops the error
VARIABLES in, out
Init == in \in Inputs /\ out = Parse(in)
Next == UNCHANGED <<in, out>>
Spec == Init /\ [][Next]_<<in, out>>
IntRange == in.k = "int" /\ in.v \notin 0..65535 => ~out.ok
IntExact == in.k = "int" /\ out.ok => out.ps[1].c = in.v
NullIsEmpty == in.k = "null" => out.ok /\ out.ps = <<>>
StrExact == in.k = "str" => (out.ok <=> \A i \in 1..Len(in.v) : in.v[i] \in 0..65535)
ListInt == in.k = "listint" => out.ok
LogPort == out.ok => \A i \in 1..Len(out.ps) : Logged(out.ps[i]) = Host(out.ps[i])
ProbeHost == out.ok /\ out.ps # <<>> => ProbePort(out.ps) = Host(out.ps[1])
AllBound == out.ok => Bound(out.ps) = Pairs(out.ps)
ProbeUrl == \A v \in Nums : "url" \in Fix \/ v = UrlPort(v)
=============================================================================
