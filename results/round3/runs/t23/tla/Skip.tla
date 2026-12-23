---- MODULE Skip ----
\* task.go:172-202 with watch: [src] where src is a directory. POSIX: a write to an existing file changes
\* the mtime of the file, not of its directory.
EXTENDS Naturals
CONSTANT Fixed
VARIABLES now, dir, file, target
vars == <<now, dir, file, target>>
Init == now = 3 /\ dir = 1 /\ file = 1 /\ target = 2
Edit == now < 6 /\ file' = now /\ now' = now + 1 /\ UNCHANGED <<dir, target>>
Create == now < 6 /\ file' = now /\ dir' = now /\ now' = now + 1 /\ UNCHANGED target
Next == Edit \/ Create
Spec == Init /\ [][Next]_vars
Max(a, b) == IF a > b THEN a ELSE b
SkipResult == target > (IF Fixed THEN Max(dir, file) ELSE dir)
NoStaleSkip == SkipResult => target > file
====
