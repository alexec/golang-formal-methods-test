------------------------------- MODULE Skip -------------------------------
\* internal/types/task.go:172-202 (Skip). Times 1..T, 0 = zero time.
\* Sources: plain file s; directory d (mtime dm) that holds an existing file (mtime fm).
\* Editing the held file changes fm only, not dm.
EXTENDS Integers
CONSTANTS T, UseDir, FixMin, FixDir
VARIABLES s, dm, fm, t1, t2
vars == <<s, dm, fm, t1, t2>>
Max(a, b) == IF a > b THEN a ELSE b
Min(a, b) == IF a < b THEN a ELSE b
Init == s \in 1..T /\ dm \in 1..T /\ fm \in 1..T /\ t1 \in 1..T /\ t2 \in 1..T
Next == UNCHANGED vars
Spec == Init /\ [][Next]_vars
Youngest == IF UseDir THEN (IF FixDir THEN Max(dm, fm) ELSE dm) ELSE s
Target == IF FixMin THEN Min(t1, t2) ELSE Max(t1, t2)
SkipIt == Target > Youngest
Sources == IF UseDir THEN {dm, fm} ELSE {s}
UpToDate == \A t \in {t1, t2}, x \in Sources : t > x
SkipSound == SkipIt => UpToDate
SkipComplete == UpToDate => SkipIt
=============================================================================
