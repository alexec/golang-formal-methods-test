------------------------------- MODULE Config -------------------------------
(* Pure functions from types/ and run.go/log_writer.go, checked over small domains.
   Each invariant is checked by its own cfg. *)
EXTENDS Integers, Sequences
VARIABLES cp, hp, form, src, dirM, tgt, inp, u
U16(i) == i % 65536
PortNums == {0,1,8080,65535,65536,70000}
Init == /\ cp \in PortNums /\ hp \in {0,9090} /\ form \in {"int","null","object"}
        /\ src \in 0..3 /\ dirM \in 0..3 /\ tgt \in 0..3
        /\ inp \in UNION {[1..k -> {"a","\n"}] : k \in 0..3} /\ u \in {0,500,1000,1500}
Next == UNCHANGED <<cp,hp,form,src,dirM,tgt,inp,u>>
Spec == Init /\ [][Next]_<<cp,hp,form,src,dirM,tgt,inp,u>>
\* ports.go:31-34 json.Unmarshal of null into int gives nil error and i=0
Parse == CASE form="int" -> <<[c |-> U16(cp), h |-> 0]>>
           [] form="null" -> <<[c |-> 0, h |-> 0]>>
           [] OTHER -> <<[c |-> U16(cp), h |-> hp]>>
GetHost(p) == IF p.h=0 THEN p.c ELSE p.h
Printed(p) == p.h                                    \* run.go:327 uses HostPort
PrintedOK == form#"null" /\ cp \in 1..65535 => Printed(Parse[1]) = GetHost(Parse[1])
RangeOK == form="int" => Parse[1].c = cp             \* out of range must be an error, not another port
NullOK == form="null" => Len(Parse) = 0
\* task.go:178-201 with watch = a directory: only the mtime of the directory itself is read.
\* Editing a file in place changes src, not dirM (dirM = last create/delete/rename in it).
Skip == tgt > dirM
SkipOK == (dirM <= src /\ Skip) => tgt > src
\* log_writer.go: bytes after the last newline stay in the buffer, no flush exists
RECURSIVE Out(_,_,_)
Out(s,buf,o) == IF s = <<>> THEN o ELSE IF Head(s)="\n" THEN Out(Tail(s),<<>>,o \o buf)
                ELSE Out(Tail(s),Append(buf,Head(s)),o)
NonNl(s) == SelectSeq(s, LAMBDA c : c # "\n")
LogOK == Out(inp,<<>>,<<>>) = NonNl(inp)
\* probe.go:84-85 period in ms, int32(seconds), 0 means the 5 s default
Period(ms) == IF ms \div 1000 = 0 THEN 5000 ELSE (ms \div 1000)*1000
PeriodOK == u > 0 => Period(u) = u
=============================================================================
