---- MODULE Config ----
(* Pure functions, transcribed. Each row of Cases is one input; BadX are the wrong results. *)
EXTENDS Naturals, Sequences, FiniteSets, TLC
CONSTANTS Check
VARIABLE in
\* tasks.go:10-18 + task_type.go:16: NamedTask gets Task's promoted UnmarshalJSON, Name stays ""
LegacyKeys(names) == {"" : n \in names}
Legacy == \A S \in SUBSET {"a","b","c"} : in=S => LegacyKeys(S)=S
\* ports.go:34-37  uint16(i)
PortNum == (in \in Nat) => (in % 65536 = in)
\* ports.go:36 leaves HostPort 0; run.go:331 prints HostPort
Banner == LET p==[c|->in,h|->0] IN p.h = (IF p.h=0 THEN p.c ELSE p.h)
\* ports.go:54-56 sorts the shared slice; task.go:113 uses Ports[0]; in = <<port1,port2>>
SortP(s) == IF s[1]>s[2] THEN <<s[2],s[1]>> ELSE s
ProbePort == SortP(in)[1]=in[1]
\* probe.go:84-87: int32(d.Seconds()), 0 => default 5s.  in = milliseconds
PeriodMs(ms) == IF ms \div 1000 = 0 THEN 5000 ELSE (ms \div 1000)*1000
Period == PeriodMs(in)=in
\* task.go:172-202: source mtime of a directory is its own mtime. in=[dir,file,target]
Skip(i) == i.target > i.dir
SkipOK == Skip(in) => in.target > in.file
\* container.go:46-47,65,78: hash covers only the Task. in= <<taskCfg,specEnv,sourceDir>> changes
HashOK == (in # <<0,0,0>>) => in[1]#0
\* strings.go:28-37: CSV split on single spaces, first record only. in = sequence of chars
RECURSIVE Split(_,_)
Split(s,cur) == IF s= <<>> \/ Head(s)="NL" THEN <<cur>> ELSE IF Head(s)=" " THEN <<cur>> \o Split(Tail(s),<<>>)
                ELSE Split(Tail(s),Append(cur,Head(s)))
RECURSIVE Words(_,_)
Words(s,cur) == LET f==IF cur= <<>> THEN <<>> ELSE <<cur>> IN
   IF s= <<>> THEN f ELSE IF Head(s) \in {" ","NL"} THEN f \o Words(Tail(s),<<>>) ELSE Words(Tail(s),Append(cur,Head(s)))
SplitOK == Split(in,<<>>)=Words(in,<<>>)
Inputs == CASE Check="Legacy" -> SUBSET {"a","b","c"}
  [] Check="PortNum" -> {80,65535,65616,70000}
  [] Check="Banner" -> {80,8080}
  [] Check="ProbePort" -> {<<80,8080>>,<<8080,80>>}
  [] Check="Period" -> {500,1000,1500,3000}
  [] Check="SkipOK" -> [dir:0..2,file:0..2,target:0..2]
  [] Check="HashOK" -> {0,1}\X{0,1}\X{0,1}
  [] Check="SplitOK" -> {<<"a"," ","b">>,<<"a"," "," ","b">>,<<"a","NL","b">>}
Init == in \in Inputs
Next == UNCHANGED in
Spec == Init /\ [][Next]_in
OK == CASE Check="Legacy" -> Legacy [] Check="PortNum" -> PortNum [] Check="Banner" -> Banner
  [] Check="ProbePort" -> ProbePort [] Check="Period" -> Period [] Check="SkipOK" -> SkipOK
  [] Check="HashOK" -> HashOK [] Check="SplitOK" -> SplitOK
====
