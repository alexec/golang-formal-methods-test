---- MODULE Waits ----
\* Three waits that must end. Kind "k8s": kubernetes.go:242-248; "http": probe.go:30; "sse": server.go:72-78.
EXTENDS Naturals
CONSTANTS Kind, Fixed, Nodes, Cap
VARIABLES pc, cancelled, n
vars == <<pc, cancelled, n>>
Init == pc = "loop" /\ cancelled = FALSE /\ n = 0
\* k8s: a finalizer/slow delete keeps the object; ctx is cancelled; Get then returns ctx error, not NotFound
Cancel == Kind = "k8s" /\ ~cancelled /\ cancelled' = TRUE /\ UNCHANGED <<pc, n>>
Poll == Kind = "k8s" /\ pc = "loop" /\ pc' = (IF Fixed /\ cancelled THEN "done" ELSE "loop") /\ UNCHANGED <<cancelled, n>>
\* http: the task accepts the connection and never answers
Http == Kind = "http" /\ pc = "loop" /\ Fixed /\ pc' = "done" /\ UNCHANGED <<cancelled, n>>
\* sse: snapshot goes into a bounded channel that nobody reads yet
Load == Kind = "sse" /\ pc = "loop" /\ n < Nodes /\ (n < Cap \/ Fixed) /\ n' = n + 1 /\ UNCHANGED <<pc, cancelled>>
Loaded == Kind = "sse" /\ pc = "loop" /\ n = Nodes /\ pc' = "done" /\ UNCHANGED <<cancelled, n>>
Next == Cancel \/ Poll \/ Http \/ Load \/ Loaded
Spec == Init /\ [][Next]_vars /\ WF_vars(Cancel) /\ WF_vars(Poll) /\ WF_vars(Http) /\ WF_vars(Load) /\ WF_vars(Loaded)
Ends == <>(pc = "done")
====
