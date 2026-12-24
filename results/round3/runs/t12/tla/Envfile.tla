---- MODULE Envfile ----
\* envfile.go:16-18,49-53 return the cached slice; task.go:158 / spec.go:39 / environ.go:17 append to it.
\* Task t has one env var. A slice is (shared, len); cells beyond len in the shared array are writable.
EXTENDS Naturals, Sequences
CONSTANTS Fixed, Lines, Cap   \* 3 lines: append growth 1,2,4 gives cap 4
T == {"X","Y"}
VARIABLES arr, pc, view
vars == <<arr,pc,view>>
Init == arr=[i \in 1..Cap |-> IF i<=Lines THEN "file" ELSE "-"] /\ pc=[t \in T |-> "start"] /\ view=[t \in T |-> <<>>]
\* append(cached, own...) in place when it fits, otherwise a private copy
Append1(t) == /\ pc[t]="start" /\ pc'=[pc EXCEPT ![t]="appended"]
              /\ IF ~Fixed /\ Lines<Cap
                 THEN arr'=[arr EXCEPT ![Lines+1]=t] /\ view'=view
                 ELSE arr'=arr /\ view'=[view EXCEPT ![t]=[i \in 1..Lines+1 |-> IF i<=Lines THEN "file" ELSE t]]
\* the later read: environ.go:17 copy, host.go:40, or ContainerCreate after an image pull
Use(t) == /\ pc[t]="appended" /\ pc'=[pc EXCEPT ![t]="used"] /\ arr'=arr
          /\ view'=(IF view[t]= <<>> THEN [view EXCEPT ![t]=[i \in 1..Lines+1 |-> arr[i]]] ELSE view)
Next == (\E t \in T: Append1(t) \/ Use(t)) \/ UNCHANGED vars
Spec == Init /\ [][Next]_vars
OwnEnv == \A t \in T: pc[t]="used" => view[t][Lines+1]=t
====
