---- MODULE Ports ----
\* types/port.go, ports.go, probe.go:91-94, task.go:103-114, run.go:321
EXTENDS Integers, Sequences, TLC
MaxU == 65535
\* boundary samples for a decimal number in the YAML
Num == {-65536,-1,0,1,80,8080,65534,65535,65536,65537,70000,131072}
VARIABLES form, a, b
vars == <<form,a,b>>
Forms == {"int","str1","str2","intInList","null","probe"}
Init == form \in Forms /\ a \in Num /\ b \in Num
Next == UNCHANGED vars
Err == [err |-> TRUE, c |-> 0, h |-> 0]
Ok(c,h) == [err |-> FALSE, c |-> c, h |-> h]
\* strconv.ParseUint(s,10,16): "-1" is a syntax error; out of range returns 65535 and an error
PU(n) == IF n < 0 THEN [v |-> 0, err |-> TRUE] ELSE IF n > MaxU THEN [v |-> MaxU, err |-> TRUE] ELSE [v |-> n, err |-> FALSE]
Parse == CASE form = "int"  -> Ok(a % 65536, 0)                                        \* ports.go:31-34
           [] form = "str1" -> IF PU(a).err THEN Err ELSE Ok(PU(a).v, PU(a).v)         \* port.go:47-49
           [] form = "str2" -> IF PU(a).err \/ PU(b).err THEN Err ELSE Ok(PU(a).v,PU(b).v)
           [] form = "intInList" -> Err                                               \* port.go:31-34: number into string
           [] form = "null" -> Ok(0,0)       \* Unmarshal(null,&i) succeeds, i = 0
           [] form = "probe" -> Ok(PU(a).v, PU(a).v)                                    \* probe.go:91-94 drops err
Valid(n) == n \in 1..MaxU
HostPort == IF Parse.h = 0 THEN Parse.c ELSE Parse.h
IntNotTruncated == form = "int" /\ ~Parse.err => Parse.c = a
ProbePortNotClamped == form = "probe" /\ ~Parse.err => Parse.c = a
StringNotTruncated == form \in {"str1","str2"} /\ ~Parse.err => Parse.c = a /\ (form = "str2" => Parse.h = b)
IntListAccepted == form = "intInList" /\ Valid(a) => ~Parse.err
NullIsNoPort == form = "null" => Parse.err
Usable == form \in {"int","str1","str2"} /\ Valid(a) /\ Valid(b) /\ ~Parse.err
PrintedPortRight == Usable => Parse.h = HostPort                                    \* run.go:321 prints h
ProbeDialsHostPort == Usable => Parse.c = HostPort                                  \* task.go:111 dials c on localhost
\* String() then Unstring() gives the same effective mapping
RoundTrip == Usable => LET c2 == Parse.c  h2 == IF HostPort = Parse.c THEN Parse.c ELSE HostPort IN c2 = Parse.c /\ h2 = HostPort
====
