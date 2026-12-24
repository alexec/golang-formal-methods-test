---- MODULE Config ----
EXTENDS Naturals, Integers, Sequences, TLC
VARIABLE x
U16(i) == i % 65536
\* ports.go:31-34
IntPort(i) == [c |-> U16(i), h |-> 0]
HostPort(p) == IF p.h=0 THEN p.c ELSE p.h
\* task.go:222-231 / phase.go:8 / run.go:491
GetType(t) == IF t#"" THEN t ELSE "Job"
IsService(t) == GetType(t)="Service"
Blocked(ph,isJob) == IF ph \in {"running","stalled"} THEN isJob ELSE ph \notin {"succeeded","skipped"}
\* probe.go:84-85,130-135, in milliseconds
PeriodMs(ms) == IF ms \div 1000 = 0 THEN 5000 ELSE (ms \div 1000)*1000
\* strings.go:28-30: one csv record, separator ' ' ; chars as 1-char strings
RECURSIVE Csv(_,_,_)
Csv(s,cur,acc) == IF s= <<>> \/ Head(s)="NL" THEN Append(acc,cur)
   ELSE IF Head(s)=" " THEN Csv(Tail(s),"",Append(acc,cur)) ELSE Csv(Tail(s),cur \o Head(s),acc)
\* container.go:226-236 : last binding for a container port wins
Bind(ps) == {ps[i] : i \in {i \in 1..Len(ps) : \A j \in 1..Len(ps) : j>i => ps[j].c#ps[i].c}}
\* container.go:46-47,65 : hash covers the task only
Hash(task,spec) == task
\* log_writer.go:25-32
RECURSIVE Lines(_,_,_)
Lines(s,buf,out) == IF s= <<>> THEN out ELSE IF Head(s)="NL" THEN Lines(Tail(s),"",Append(out,buf)) ELSE Lines(Tail(s),buf \o Head(s),out)
Init == x=0
Next == UNCHANGED x
Spec == Init /\ [][Next]_x
PortRange      == IntPort(70000).c = 70000
PrintedPort    == IntPort(8080).h = HostPort(IntPort(8080))      \* run.go:330 prints .HostPort
LowerService   == IsService("service")
LowerJobBlocks == Blocked("running", GetType("job")="Job")
SubSecond      == PeriodMs(500) = 500
CsvSpaces      == Csv(<<"a"," "," ","b">>,"",<<>>) = <<"a","b">>
CsvLines       == Csv(<<"a","NL","b">>,"",<<>>) = <<"a","b">>
TwoHostPorts   == Bind(<<[c|->80,h|->8080],[c|->80,h|->8081]>>) = {[c|->80,h|->8080],[c|->80,h|->8081]}
SpecEnvHash    == Hash("t",[env|->"A=1"]) # Hash("t",[env|->"A=2"])
LastLine       == Lines(<<"a","NL","b">>,"",<<>>) = <<"a","b">>
Sanity         == Blocked("running",TRUE) /\ ~Blocked("running",FALSE) /\ IntPort(8080).c=8080 /\ PeriodMs(3000)=3000
====
