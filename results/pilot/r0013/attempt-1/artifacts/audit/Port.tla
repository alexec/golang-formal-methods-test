------------------------------ MODULE Port ------------------------------
EXTENDS Naturals, TLC

CONSTANTS Component
VARIABLES supplied, accepted, value
vars == <<supplied, accepted, value>>

Init == /\ supplied = Component /\ accepted = FALSE /\ value = 0
Parse ==
  /\ supplied \in Nat
  /\ accepted' = TRUE
  /\ value' = supplied % 65536
  /\ supplied' = supplied
Next == Parse
Spec == Init /\ [][Next]_vars
RangeInvariant == accepted => value = supplied
=============================================================================
