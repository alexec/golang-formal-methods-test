------------------------------- MODULE Conf -------------------------------
(* Pure configuration functions, checked over small domains. x is the input. *)
EXTENDS Integers, Sequences, TLC
CONSTANT Which
VARIABLE x
U16(i) == i % 65536
Types == {"","Job","Service","job","service"}
Dom == CASE Which="portrange" -> {-1,80,65535,65536,70000}
  [] Which="portlog" -> [form:{"int","string","object"}, p:{8080}]
  [] Which="skip" -> [dir:{1}, nested:{1,5}, target:{3}]            \* mtimes
  [] Which="type" -> [type:Types, phase:{"running"}]
  [] Which="lines" -> {<<"one">>,<<"one","two">>}                    \* records of a string
  [] Which="period" -> {500,1000,1500}                               \* ms
  [] Which="hash" -> [taskEnv:{1,2}, specEnv:{1,2}]
  [] Which="emptyports" -> [ports:{"nil","empty","one"}]
\* ports.go:29-32
PortAccepted == Which="portrange" => (x \in 0..65535 \/ U16(x)=x)
\* ports.go:31, port.go:47-49, run.go:326-327 : HostPort raw is logged
HostPort(r) == IF r.form="string" THEN r.p ELSE 0     \* object without hostPort
PortLogged == Which="portlog" => HostPort(x)=x.p
\* task.go:171-202 : Watch contains a directory; only its own mtime is read
SkipT(r) == r.target > r.dir
SkipSound == Which="skip" => (SkipT(x) => x.target > x.dir /\ x.target > x.nested)
\* task.go:204, phase.go:9, documented values are "service" and "job"
IsJob(r) == (IF r.type="" THEN "Job" ELSE r.type)="Job"
TypeSound == Which="type" => ((x.type \in {"job","Job",""}) => IsJob(x))
\* strings.go:28-37 : csv.Reader.Read returns only the first record
AllLinesUsed == Which="lines" => <<x[1]>> = x
\* probe.go:84-85,130-135 : int32(Seconds()), then 0 means 5 s
Eff(ms) == IF ms \div 1000 = 0 THEN 5000 ELSE (ms \div 1000)*1000
PeriodSound == Which="period" => Eff(x)=x
\* container.go:46-47,65 : the hash covers the task only. Old container had 1/1
Reuse(r) == r.taskEnv=1
HashSound == Which="hash" => (Reuse(x) => x.specEnv=1)
\* run.go:473,487 / task.go:112 for type: Service
ServiceStarts(r) == r.ports="nil" \/ (r.ports="one")   \* direct, or via default probe
ReadyPossible == Which="emptyports" => ServiceStarts(x)
Init == x \in Dom
Next == UNCHANGED x
Spec == Init /\ [][Next]_x
=============================================================================
