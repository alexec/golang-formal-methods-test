---- MODULE Config ----
\* pure functions of internal/types, transcribed; TLC enumerates small inputs
EXTENDS Integers, Sequences, FiniteSets
VARIABLE in
None == "none"
Inputs == [k:{"port"}, n:{-1,0,1,80,65535,65536,70000}] \cup [k:{"type"}, s:{"Service","service","Job","job"}]
  \cup [k:{"period"}, ms:{500,1000,1500,2000}] \cup [k:{"probe"}, tcp:BOOLEAN, http:BOOLEAN]
  \cup [k:{"skip"}, dirM:0..2, fileM:0..2, target:0..2] \cup [k:{"words"}, s:{<<"a">>,<<"a"," ","b">>,<<"a"," "," ","b">>,<<"a","NL","b">>}]
  \cup [k:{"null"}, prior:{0}] \cup [k:{"done"}, phase:{"succeeded","skipped"}, pol:{"Always","Never","OnFailure"}]
  \cup [k:{"hash"}, task:0..1, specEnv:0..1, image:0..1] \cup [k:{"sync"}, dev:{"file","/dev/null"}]
  \cup [k:{"hostport"}, h:{0,9000}] \cup [k:{"restartcase"}, s:{"Never","never"}]
Init == in \in Inputs
Next == UNCHANGED in
Spec == Init /\ [][Next]_in
\* ports.go:31-35  uint16(i), no range check
PortRange == in.k="port" => (in.n % 65536 = in.n)
\* task.go:204-207 + task_type.go; the doc at task.go:37 says "service" or "job"
IsService(s) == s="Service"
TypeCase == in.k="type" => (in.s \in {"service","Service"} => IsService(in.s))
\* probe.go:84-85,130-134  int32(period.Seconds()), 0 means 5 s
Trunc == IF in.ms \div 1000 = 0 THEN 5000 ELSE (in.ms \div 1000)*1000
PeriodKept == in.k="period" => Trunc=in.ms
\* task.go:17-33 accepts all probes; internal/probe.go:42-43 panics if there is no action
ProbeUsable == in.k="probe" => in.tcp \/ in.http
\* task.go:178-201 stat of the watched directory only; directory mtime does not change when a file in it is edited
Skip == in.target > in.dirM
SkipSound == in.k="skip" => (Skip => in.target > in.fileM)
\* strings.go:28-36 csv reader with Comma ' ', one Read()
RECURSIVE Split(_,_,_)
Split(s,cur,out) == IF s= <<>> \/ Head(s)="NL" THEN Append(out,cur)
  ELSE IF Head(s)=" " THEN Split(Tail(s),<<>>,Append(out,cur)) ELSE Split(Tail(s),Append(cur,Head(s)),out)
Words == Split(in.s,<<>>,<<>>)
WordsNoEmpty == in.k="words" => \A i \in 1..Len(Words): Words[i] # <<>>
WordsAll == in.k="words" => (Len(SelectSeq(in.s,LAMBDA c: c="b"))>0 => \E i \in 1..Len(Words): Words[i]= <<"b">>)
\* ports.go:31-35: json null into int gives 0 and no error; a Port is appended
NullNoop == in.k="null" => in.prior+1 = in.prior
\* run.go:304-318 a complete task leaves pendingTasks unless its policy is Always
Left == in.pol # "Always"
SkippedIsDone == in.k="done" => (in.phase="skipped" => Left)
\* container.go:46-47,78-79 hash of the task only; same hash means no build, no pull, no create
Reuse == in.task=0   \* existing container was made with <<0,0,0>>
ReuseSound == in.k="hash" => (Reuse => in.specEnv=0 /\ in.image=0)
\* run.go:539 fsync gives EINVAL on /dev/null (fsync(2)); the write then fails
LogWritable == in.k="sync" => in.dev#"/dev/null"
\* run.go:335 prints HostPort, not GetHostPort()
PrintedPort == in.k="hostport" => in.h # 0
====
