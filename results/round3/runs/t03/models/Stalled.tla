---- MODULE Stalled ----
(* task_node.go:57-67 markStalled, verified/phase Blocked, run.go:289-323 completion.
   Service S (has ports), child C which gets a string event (e.g. file watch). *)
CONSTANTS Fix, Policy
VARIABLES phase, was, ready, proc, child, exitOK
v == <<phase,was,ready,proc,child,exitOK>>
Init == phase="starting" /\ was="-" /\ ready=FALSE /\ proc="up" /\ child=FALSE /\ exitOK=FALSE
Stall == phase \in {"starting","running"} /\ phase'="stalled" /\ was'=phase /\ UNCHANGED <<ready,proc,child,exitOK>>
Ready == ~ready /\ ready'=TRUE /\ phase'="running" /\ UNCHANGED <<was,proc,child,exitOK>>
Up == phase="running" \/ (phase="stalled" /\ (Fix => was="running"))
ChildEvent == Up /\ child'=TRUE /\ UNCHANGED <<phase,was,ready,proc,exitOK>>
Pill == Up /\ Policy#"Always" /\ exitOK'=TRUE /\ UNCHANGED <<phase,was,ready,proc,child>>
Next == Stall \/ Ready \/ ChildEvent \/ Pill
Spec == Init /\ [][Next]_v
ChildNeedsReady == child => ready
ExitNeedsReady == exitOK => ready
ExitNeedsProcessEnd == exitOK => proc="ended"
====
