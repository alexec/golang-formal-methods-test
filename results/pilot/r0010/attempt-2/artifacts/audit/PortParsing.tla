---- MODULE PortParsing ----
EXTENDS Naturals, Sequences

(* A finite abstraction of the two implementation paths:
   Unstring("bad:123") returns nil error after the first ParseUint error is
   overwritten by the second result; a numeric Ports value is cast to uint16. *)
CONSTANTS Bad, Overflow, Good
VARIABLES input, valid
Inputs == {Bad, Overflow, Good}
ExpectedValid == [Bad |-> FALSE, Overflow |-> FALSE, Good |-> TRUE]
ObservedValid == [Bad |-> TRUE, Overflow |-> TRUE, Good |-> TRUE]

Init == input \in Inputs /\ valid = ObservedValid[input]
vars == <<input, valid>>
Next == UNCHANGED vars
Spec == Init /\ [][Next]_vars

ParserMatchesExpected == valid = ExpectedValid[input]
THEOREM Spec => []ParserMatchesExpected
====
