-------------------------------- MODULE Config --------------------------------
\* Pure decisions of internal/types, container.go and log_writer.go over small input domains.
EXTENDS Integers, Sequences
CONSTANT Fix
VARIABLES typ, port, dirM, fileM, tgtM, env1, env2, str
vars == <<typ,port,dirM,fileM,tgtM,env1,env2,str>>
Seqs == UNION {[1..n -> {"a"," "}]: n \in 1..4}
Init ==
        /\ typ \in {"Job","Service","job","service"} /\ port \in {-1,8080,65535,65536,70000}
        /\ dirM \in 1..3 /\ fileM \in 1..3 /\ tgtM \in 1..3
        /\ env1 \in {"x","y"} /\ env2 \in {"x","y"} /\ str \in Seqs
Next == UNCHANGED vars
Spec == Init /\ [][Next]_vars
Lower(s) == CASE s="Job"->"job" [] s="Service"->"service" [] OTHER->s
Norm(s) == IF Fix THEN (CASE Lower(s)="job"->"Job" [] OTHER->"Service") ELSE s
\* task_node.go:128-130 + phase.go: a running parent blocks iff type = "Job"
RunningJobBlocks == Lower(typ)="job" => Norm(typ)="Job"
\* run.go:498: the service branch
ServiceIsService == Lower(typ)="service" => Norm(typ)="Service"
\* ports.go:31-34: uint16(i), otherwise reject (-2)
Parsed == IF Fix /\ port \notin 1..65535 THEN -2 ELSE port % 65536
PortKept == Parsed = port \/ Parsed = -2
\* ports.go:33 + run.go:334: HostPort of an integer port, as printed
PrintedPort == (IF Fix THEN port % 65536 ELSE 0) = port % 65536
\* task.go:178-201: only the directory's own mtime is compared. A file edit in place does not change it.
Skip == tgtM > (IF Fix /\ fileM>dirM THEN fileM ELSE dirM)
SkipOnlyIfUpToDate == Skip => tgtM > fileM
\* container.go:46-79: the hash has only Task; env1/env2 is the workflow env of the old/new kit run
Reuse == IF Fix THEN env1=env2 ELSE TRUE
ReusedContainerHasCurrentEnv == Reuse => env1=env2
\* strings.go:28-36: the csv reader with Comma=' ' yields one field per separator
RECURSIVE Split(_,_)
Split(s,cur) == IF s= <<>> THEN <<cur>> ELSE IF Head(s)=" " THEN <<cur>> \o Split(Tail(s),<<>>)
                ELSE Split(Tail(s),Append(cur,Head(s)))
Ne(x) == x # <<>>
Args == IF Fix THEN SelectSeq(Split(str,<<>>),Ne) ELSE Split(str,<<>>)
NoEmptyArgs == \A k \in 1..Len(Args): Args[k] # <<>>
\* log_writer.go:25-32: read "a" as a byte and " " as newline; the rest stays in the buffer at exit
AllLogged == Fix \/ str[Len(str)]=" "
=============================================================================
