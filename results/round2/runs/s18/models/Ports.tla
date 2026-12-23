---- MODULE Ports ----
\* types/port.go, types/ports.go, types/task.go:103-114, run.go:321. One state per input.
EXTENDS Integers
CONSTANTS FixProbe, FixRange, FixLog
VARIABLE in
Vals == {-1,0,1,80,8080,9090,65535,65536,70000,73616}
Ok(v) == v \in 0..65535                       \* strconv.ParseUint(_,10,16)
Init == in \in [form: {"int","str1"}, c: Vals, h: {0}] \cup [form: {"str2","obj"}, c: Vals, h: Vals]
Next == UNCHANGED in
Rej == [ok |-> FALSE, c |-> 0, h |-> 0]
Parse == CASE in.form="int"  -> IF FixRange /\ ~Ok(in.c) THEN Rej
                                ELSE [ok |-> TRUE, c |-> in.c % 65536, h |-> 0]    \* ports.go:31-34 uint16(i)
           [] in.form="str1" -> IF Ok(in.c) THEN [ok |-> TRUE, c |-> in.c, h |-> in.c] ELSE Rej
           [] OTHER          -> IF Ok(in.c) /\ Ok(in.h) THEN [ok |-> TRUE, c |-> in.c, h |-> in.h] ELSE Rej
HostPort(p) == IF p.h=0 THEN p.c ELSE p.h     \* GetHostPort
ProbePort(p) == IF FixProbe THEN HostPort(p) ELSE p.c                                \* task.go:111
LogPort(p) == IF FixLog THEN HostPort(p) ELSE p.h                                    \* run.go:321
ProbesHostPort == Parse.ok => ProbePort(Parse) = HostPort(Parse)
NoWrap == Parse.ok => Parse.c = in.c
LogsHostPort == Parse.ok => LogPort(Parse) = HostPort(Parse)
====
