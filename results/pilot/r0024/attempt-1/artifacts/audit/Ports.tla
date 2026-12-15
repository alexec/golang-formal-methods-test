------------------------------ MODULE Ports ------------------------------
EXTENDS Naturals
VARIABLES firstOK, secondOK, success
vars == <<firstOK, secondOK, success>>
Init == /\ firstOK = FALSE /\ secondOK = TRUE /\ success = FALSE
Parse == /\ success' = secondOK
         /\ UNCHANGED <<firstOK, secondOK>>
Spec == Init /\ [][Parse]_vars
AllComponentsParsed == success => firstOK /\ secondOK
=============================================================================
