---- MODULE Config ----
\* Pure functions of types/ and proc/container.go over small domains. Strings are sequences of characters.
EXTENDS Naturals, Sequences
VARIABLES a, b
RECURSIVE Join(_), SplitSp(_, _)
Join(s) == IF s = <<>> THEN <<>> ELSE IF Len(s) = 1 THEN s[1] ELSE s[1] \o <<" ">> \o Join(Tail(s))
\* encoding/csv with Comma=' ' and no quotes: every separator ends a field
SplitSp(s, cur) == IF s = <<>> THEN <<cur>> ELSE IF Head(s) = " " THEN <<cur>> \o SplitSp(Tail(s), <<>>) ELSE SplitSp(Tail(s), Append(cur, Head(s)))
Words == {<<"x">>, <<"y">>, <<"x"," ","y">>}
Lists == {<<w>> : w \in Words} \cup {<<v, w>> : v, w \in Words}
Envs == [{"FOO"} -> {"1","2"}]
Mask(e) == [k \in DOMAIN e |-> "***"]
Tasks == [env : Envs, args : Lists]
HashInput(t) == [env |-> Mask(t.env), args |-> Join(t.args)]
Init == (a \in Tasks /\ b \in Tasks)
Next == UNCHANGED <<a, b>>
Spec == Init /\ [][Next]_<<a, b>>
\* container.go:46-47,65: equal hash input => container reused
EnvChangeSeen == (a.args = b.args /\ a.env # b.env) => HashInput(a) # HashInput(b)
ArgsChangeSeen == (a.env = b.env /\ a.args # b.args) => HashInput(a) # HashInput(b)
\* strings.go:28-46
RoundTrip == SplitSp(Join(a.args), <<>>) = a.args
NoEmptyArg == \A i \in 1..Len(SplitSp(<<"x"," "," ","y">>, <<>>)) : SplitSp(<<"x"," "," ","y">>, <<>>)[i] # <<>>
\* ports.go:31-34
Uint16(n) == n % 65536
PortKept == \A n \in {80, 8080, 65535, 70000} : Uint16(n) = n
\* ports.go:33 leaves HostPort 0; run.go:331 prints HostPort, not GetHostPort()
FromInt(n) == [c |-> Uint16(n), h |-> 0]
PrintedPortReal == LET p == FromInt(8080) IN p.h = (IF p.h = 0 THEN p.c ELSE p.h)
\* probe.go(types):84-85,131: period in ms -> int32 seconds -> 0 means 5 s
Period(ms) == IF ms \div 1000 = 0 THEN 5000 ELSE (ms \div 1000) * 1000
PeriodKept == \A ms \in {500, 1000, 1500, 2000} : Period(ms) = ms
\* container.go:97
Pulls(policy, present) == policy # "Never"
IfNotPresentHonoured == ~Pulls("IfNotPresent", TRUE)
====
