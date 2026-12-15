----------------------------- MODULE UIQueue -----------------------------
EXTENDS Naturals
CONSTANTS Cap, Total
VARIABLES q, sent, ui
vars == <<q, sent, ui>>
Init == /\ q = Cap - 1 /\ sent = Cap - 1 /\ ui = FALSE
Send == /\ sent < Total /\ q < Cap
        /\ q' = q + 1 /\ sent' = sent + 1 /\ UNCHANGED ui
Drain == /\ ui /\ q > 0
         /\ q' = q - 1 /\ UNCHANGED <<sent, ui>>
Next == Send \/ Drain
Spec == Init /\ [][Next]_vars
Capacity == ~ui /\ sent < Total => q < Cap
=============================================================================
