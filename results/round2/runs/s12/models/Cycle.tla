---- MODULE Cycle ----
\* dag.go:37-76 findCycle on every graph over Node; edge <<p,c>> means c depends on p.
EXTENDS Naturals, Sequences, FiniteSets
CONSTANTS Node, Fixed
VARIABLES E, state, stack, res
vars == <<E,state,stack,res>>
Kids(n) == {c \in Node : <<n,c>> \in E}
Root(n) == \A p \in Node : <<p,n>> \notin E
Init == E \in SUBSET (Node \X Node) /\ state=[n \in Node|->0] /\ stack= <<>> /\ res="?"
Start(n) == res="?" /\ stack= <<>> /\ state[n]=0 /\ (Fixed \/ Root(n))
            /\ state'=[state EXCEPT ![n]=1] /\ stack'= <<[n|->n,todo|->Kids(n)]>> /\ UNCHANGED <<E,res>>
Top == stack[Len(stack)]
Visit(c) == /\ res="?" /\ stack # <<>> /\ c \in Top.todo
            /\ LET s2 == [stack EXCEPT ![Len(stack)].todo=@ \ {c}] IN
               CASE state[c]=1 -> res'="cycle" /\ UNCHANGED <<state,stack>>
                 [] state[c]=0 -> state'=[state EXCEPT ![c]=1] /\ stack'=Append(s2,[n|->c,todo|->Kids(c)]) /\ UNCHANGED res
                 [] OTHER -> stack'=s2 /\ UNCHANGED <<state,res>>
            /\ UNCHANGED E
Pop == res="?" /\ stack # <<>> /\ Top.todo={} /\ state'=[state EXCEPT ![Top.n]=2]
       /\ stack'=SubSeq(stack,1,Len(stack)-1) /\ UNCHANGED <<E,res>>
Finish == res="?" /\ stack= <<>> /\ (\A n \in Node : state[n]=0 => ~(Fixed \/ Root(n)))
          /\ res'="accept" /\ UNCHANGED <<E,state,stack>>
Next == (\E n \in Node : Start(n) \/ Visit(n)) \/ Pop \/ Finish
Spec == Init /\ [][Next]_vars
RECURSIVE Reach(_,_)
Reach(S,k) == IF k=0 THEN S ELSE Reach(S \cup UNION {Kids(n) : n \in S}, k-1)
Cyclic == \E n \in Node : n \in Reach(Kids(n), Cardinality(Node))
Refused == res="accept" => ~Cyclic
NoFalseAlarm == res="cycle" => Cyclic
\* an accepted workflow has a first task to run (run.go:92-96), else the main loop waits for ever
CanStart == res="accept" => \E n \in Node : Root(n)
====
