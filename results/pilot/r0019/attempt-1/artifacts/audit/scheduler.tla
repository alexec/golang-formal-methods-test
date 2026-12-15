---- MODULE scheduler ----
EXTENDS Naturals, Sequences, TLC

CONSTANTS A, B, C
ASSUME A # B /\ B # C /\ A # C
Tasks == {A, B, C}
Parents == [A |-> {}, B |-> {}, C |-> {A, B}]

VARIABLES phase, gen, seen, starts, q
vars == <<phase, gen, seen, starts, q>>

Init == /\ phase = [t \in Tasks |-> "pending"]
        /\ gen = [t \in Tasks |-> 0]
        /\ seen = [t \in Tasks |-> [p \in Parents[t] |-> 0]]
        /\ starts = [t \in Tasks |-> 0]
        /\ q = <<A, B>>

RootStart(t) == /\ t \in {A, B}
              /\ phase[t] = "pending"
              /\ phase' = [phase EXCEPT ![t] = "running"]
              /\ UNCHANGED <<gen, seen, starts, q>>

Ready(t) == /\ t \in Tasks
            /\ phase[t] = "running"
            /\ phase' = [phase EXCEPT ![t] = "succeeded"]
            /\ gen' = [gen EXCEPT ![t] = @ + 1]
            /\ q' = Append(q, C)
            /\ UNCHANGED <<seen, starts>>

Dispatch == /\ Len(q) > 0
            /\ LET t == Head(q) IN
               /\ q' = Tail(q)
               /\ IF t = C /\ phase[A] = "succeeded" /\ phase[B] = "succeeded"
                     /\ (seen[C][A] < gen[A] \/ seen[C][B] < gen[B])
                  THEN /\ starts' = [starts EXCEPT ![C] = @ + 1]
                       /\ seen' = [seen EXCEPT ![C] = [A |-> gen[A], B |-> gen[B]]]
                       /\ phase' = [phase EXCEPT ![C] = "running"]
                  ELSE /\ UNCHANGED <<starts, seen, phase>>
            /\ UNCHANGED gen

Next == RootStart(A) \/ RootStart(B) \/ Ready(A) \/ Ready(B) \/ Ready(C) \/ Dispatch
Spec == Init /\ [][Next]_vars

NoDuplicate == starts[C] <= 1
THEOREM Spec => []NoDuplicate
====
