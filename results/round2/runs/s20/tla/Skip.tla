------------------------------ MODULE Skip ------------------------------
\* internal/types/task.go Skip. Times 1..4; target 0 = missing file.
\* Source 1 is a plain file. Source 2 is a directory: Stat sees dirM, the
\* directory's own mtime; inM is the mtime of a file edited inside it.
EXTENDS Naturals
CONSTANTS FixOldest, FixDir, UseDir
VARIABLES tgt, srcM, dirM, inM
vars == <<tgt, srcM, dirM, inM>>
T == 1..4
Init == tgt \in [1..2 -> 0..4] /\ srcM \in T
        /\ IF UseDir THEN dirM \in T /\ inM \in T ELSE dirM=1 /\ inM=1
Next == UNCHANGED vars
Spec == Init /\ [][Next]_vars
Max(a,b) == IF a>b THEN a ELSE b
Min(a,b) == IF a<b THEN a ELSE b
Youngest == Max(srcM, IF FixDir THEN Max(dirM,inM) ELSE dirM)
Skip == /\ tgt[1]#0 /\ tgt[2]#0
        /\ (IF FixOldest THEN Min(tgt[1],tgt[2]) ELSE Max(tgt[1],tgt[2])) > Youngest
SkipSound == Skip => \A i \in 1..2 : tgt[i] > srcM /\ tgt[i] > dirM /\ tgt[i] > inM
==========================================================================
