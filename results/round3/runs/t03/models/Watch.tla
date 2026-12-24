---- MODULE Watch ----
(* run.go:163-167 CompareAndSwap(changed), 353-378 dispatch. Parent P, watched child C. *)
EXTENDS Naturals, Sequences
CONSTANTS Fix
VARIABLES parent, ver, changed, q, built, deb
v == <<parent,ver,changed,q,built,deb>>
Init == parent="running" /\ ver=1 /\ changed=FALSE /\ q= <<>> /\ built=0 /\ deb=FALSE
Edit == ver<3 /\ ver'=ver+1 /\ deb'=TRUE /\ UNCHANGED <<parent,changed,q,built>>
Debounce == /\ deb /\ deb'=FALSE /\ changed'=TRUE
            /\ q'=IF changed THEN q ELSE Append(q,"string")
            /\ UNCHANGED <<parent,ver,built>>
ParentDone == parent="running" /\ parent'="succeeded" /\ q'=Append(q,"child")
              /\ UNCHANGED <<ver,changed,built,deb>>
Main == /\ q# <<>> /\ q'=Tail(q)
        /\ LET str == Head(q)="string" IN
           IF parent#"succeeded"                       \* blocked: continue
           THEN changed'=(IF Fix /\ str THEN FALSE ELSE changed) /\ UNCHANGED built
           ELSE changed'=(IF str THEN FALSE ELSE changed) /\ built'=ver
        /\ UNCHANGED <<parent,ver,deb>>
Next == Edit \/ Debounce \/ ParentDone \/ Main
Spec == Init /\ [][Next]_v /\ WF_v(Debounce) /\ WF_v(ParentDone) /\ WF_v(Main)
EditsArePickedUp == <>[](built=ver)
====
