--------------------------------- MODULE Skip ---------------------------------
\* Task.Skip, types/task.go:171-202, with two targets and one source, mtimes 1..3.
EXTENDS Naturals
CONSTANT Fix
VARIABLES src, t1, t2
Init == src \in 1..3 /\ t1 \in 1..3 /\ t2 \in 1..3
Next == UNCHANGED <<src,t1,t2>>
Max(a,b) == IF a > b THEN a ELSE b
Min(a,b) == IF a < b THEN a ELSE b
Skip == (IF Fix THEN Min(t1,t2) ELSE Max(t1,t2)) > src
SkipOnlyIfAllNewer == Skip => (t1 > src /\ t2 > src)
===============================================================================
