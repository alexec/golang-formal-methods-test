---- MODULE Cycle ----
\* dag.go:37-76 findCycle, stepped as an explicit DFS, over every graph on Nodes.
EXTENDS Naturals, Sequences, FiniteSets
CONSTANTS Nodes, Fixed   \* Fixed: start DFS at every unvisited node
VARIABLES E, state, stack, todo, result    \* <<p,c>> \in E: c depends on p
vars == <<E, state, stack, todo, result>>
Ch(n) == {c \in Nodes: <<n,c>> \in E}
Par(n) == {p \in Nodes: <<p,n>> \in E}
Init == E \in SUBSET (Nodes \X Nodes) /\ state=[n \in Nodes |-> "unvisited"] /\ stack = <<>>
        /\ todo=[n \in Nodes |-> {}] /\ result="run"
Enter(n) == state'=[state EXCEPT ![n]="onStack"] /\ stack'=Append(stack,n) /\ todo'=[todo EXCEPT ![n]=Ch(n)]
Startable == {n \in Nodes: state[n]="unvisited" /\ (Fixed \/ Par(n)={})}                      \* :69
Top == stack[Len(stack)]
Step == /\ result="run" /\ UNCHANGED E
        /\ IF stack = <<>> THEN
             IF Startable={} THEN result'="nil" /\ UNCHANGED <<state,stack,todo>>
             ELSE \E n \in Startable: Enter(n) /\ UNCHANGED result
           ELSE IF todo[Top]={} THEN /\ state'=[state EXCEPT ![Top]="done"]
                                     /\ stack'=SubSeq(stack,1,Len(stack)-1) /\ UNCHANGED <<todo,result>>
           ELSE \E c \in todo[Top]:
                  CASE state[c]="onStack" -> result'="cycle" /\ UNCHANGED <<state,stack,todo>>
                    [] state[c]="done" -> todo'=[todo EXCEPT ![Top]=@ \ {c}] /\ UNCHANGED <<state,stack,result>>
                    [] OTHER -> /\ state'=[state EXCEPT ![c]="onStack"] /\ stack'=Append(stack,c)
                                /\ todo'=[todo EXCEPT ![Top]=@ \ {c}, ![c]=Ch(c)] /\ UNCHANGED result
Spec == Init /\ [][Step]_vars
\* a graph is cyclic iff some nonempty set has every member with a parent inside the set
Cyclic == \E S \in SUBSET Nodes: S#{} /\ \A n \in S: Par(n) \cap S # {}
Refused == result="nil" => ~Cyclic
NoFalseAlarm == result="cycle" => Cyclic
====
