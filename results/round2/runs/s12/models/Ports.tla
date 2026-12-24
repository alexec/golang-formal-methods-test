---- MODULE Ports ----
\* ports.go:31-35, port.go:42-76, task.go:110-111, probe.go:91-94, run.go:321.
\* An input is an integer JSON scalar, a "c" or "c:h" string, or a probe URL port.
EXTENDS Integers
CONSTANT Fixed
U == 65536
Vals == {-1,0,80,8080,65535,65536,70000,99999}
VARIABLE in
Init == in \in [k:{"int"},c:Vals,h:{0}] \cup [k:{"one"},c:Vals,h:{0}] \cup [k:{"two"},c:Vals,h:Vals] \cup [k:{"url"},c:Vals \ {-1},h:{0}]
Next == UNCHANGED in
Spec == Init /\ [][Next]_in
Valid(x) == x \in 0..U-1            \* strconv.ParseUint(_,10,16) succeeds
Sat(x) == IF x<0 THEN 0 ELSE IF x>=U THEN U-1 ELSE x \* its value when the error is ignored
Err == CASE in.k="int" -> Fixed /\ ~Valid(in.c)
         [] in.k="one" -> ~Valid(in.c)
         [] in.k="two" -> ~Valid(in.c) \/ ~Valid(in.h)
         [] in.k="url" -> Fixed /\ ~Valid(in.c)
Cont == IF in.k="int" THEN in.c % U ELSE Sat(in.c)
HostRaw == CASE in.k="int" -> 0 [] in.k="one" -> Cont [] in.k="two" -> Sat(in.h) [] OTHER -> 0
Host == IF HostRaw=0 THEN Cont ELSE HostRaw        \* GetHostPort
ProbePort == IF Fixed THEN Host ELSE Cont           \* task.go:111
LogPort == IF Fixed THEN Host ELSE HostRaw          \* run.go:321
IsPort == in.k # "url" /\ ~Err
ProbeOnHostPort == IsPort => ProbePort=Host
LogsHostPort == IsPort => LogPort=Host
IntInRange == in.k="int" /\ ~Err => Cont=in.c
UrlInRange == in.k="url" /\ ~Err => Cont=in.c
StringInRange == in.k \in {"one","two"} /\ ~Err => Cont=in.c
====
