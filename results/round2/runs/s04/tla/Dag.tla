-------------------------------- MODULE Dag --------------------------------
(* dag.go findCycle, transcribed as a DFS, on every graph with 3 nodes. *)
EXTENDS Naturals, FiniteSets
CONSTANT AllStarts     \* FALSE: as written, only nodes without parents start a DFS
N == {"a","b","c"}
VARIABLE E
Parents(n) == {p \in N : <<p, n>> \in E}
Kids(n) == {c \in N : <<n, c>> \in E}
RECURSIVE Visit(_, _), Each(_, _)
Visit(n, s) == LET r == Each(Kids(n), [s EXCEPT !.st[n] = "on"])
               IN IF r.cyc THEN r ELSE [r EXCEPT !.st[n] = "done"]
Each(S, s) == IF S = {} \/ s.cyc THEN s ELSE
  LET c == CHOOSE x \in S : TRUE
  IN Each(S \ {c}, CASE s.st[c] = "on" -> [s EXCEPT !.cyc = TRUE]
                     [] s.st[c] = "un" -> Visit(c, s) [] OTHER -> s)
RECURSIVE Top(_, _)
Top(S, s) == IF S = {} \/ s.cyc THEN s ELSE
  LET n == CHOOSE x \in S : TRUE
  IN Top(S \ {n}, IF (AllStarts \/ Parents(n) = {}) /\ s.st[n] = "un" THEN Visit(n, s) ELSE s)
Found == Top(N, [st |-> [n \in N |-> "un"], cyc |-> FALSE]).cyc
RECURSIVE Peel(_)      \* acyclic iff repeatedly removing parentless nodes empties the graph
Peel(S) == LET T == {n \in S : Parents(n) \cap S = {}} IN IF T = {} THEN S ELSE Peel(S \ T)
Init == E \in SUBSET (N \X N)
Next == UNCHANGED E
Spec == Init /\ [][Next]_E
CycleReported == Found <=> Peel(N) # {}
\* an accepted graph where every task has a parent: no initial event, for ever
AcceptedCanStart == ~Found => \E n \in N : Parents(n) = {}
=============================================================================
