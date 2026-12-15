---- MODULE Ports ----
EXTENDS TLC

CONSTANT Bad, Good, Zero
VARIABLES input, accepted, container, host

vars == <<input, accepted, container, host>>

Init == /\ input = "bad:80"
        /\ accepted = FALSE
        /\ container = Zero
        /\ host = Zero

\* Abstraction of Port.Unstring: the first ParseUint error is overwritten
\* by the second component's successful ParseUint result.
ImplAccept == /\ input = "bad:80"
              /\ accepted' = TRUE
              /\ container' = Zero
              /\ host' = 80
              /\ UNCHANGED input

NoAccept == /\ input # "bad:80"
            /\ accepted' = accepted
            /\ UNCHANGED <<input, container, host>>

Next == ImplAccept \/ NoAccept
Spec == Init /\ [][Next]_vars
EveryComponentValid == accepted => input # "bad:80"

====
