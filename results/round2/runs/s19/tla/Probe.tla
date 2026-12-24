------------------------------- MODULE Probe -------------------------------
\* internal/probe.go:19-56 (probeLoop). One step = one probe iteration.
EXTENDS Integers, Sequences
CONSTANTS F, S, MaxLen, FixReset
VARIABLES succ, fail, consec, hist, declared
vars == <<succ, fail, consec, hist, declared>>
Init == succ = 0 /\ fail = 0 /\ consec = 0 /\ hist = <<>> /\ declared = FALSE
Step(ok) ==
  /\ ~declared /\ Len(hist) < MaxLen
  /\ hist' = Append(hist, IF ok THEN "ok" ELSE "fail")
  /\ consec' = IF ok THEN 0 ELSE consec + 1            \* ghost: true run of failures
  /\ succ' = IF ok THEN succ + 1 ELSE 0                \* :46, :48
  /\ fail' = IF ok THEN (IF FixReset THEN 0 ELSE fail) ELSE fail + 1  \* :49
  /\ declared' = (succ' # S /\ fail' = F)              \* :52-56
Next == \E ok \in BOOLEAN : Step(ok)
Spec == Init /\ [][Next]_vars
OnlyAfterConsecutive == declared => consec >= F
DeclaredWhenDue == consec >= F => declared
=============================================================================
