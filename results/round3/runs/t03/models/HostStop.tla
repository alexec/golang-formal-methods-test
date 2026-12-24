---- MODULE HostStop ----
(* proc/host.go:24-81. exec.CommandContext kills the leader on ctx.Done; stop() signals the
   group with TERM, sleeps, KILLs; Run returns when Wait returns; kit does not wait for stop(). *)
CONSTANTS Fix, DescHoldsPipe
VARIABLES ctx, leader, desc, stop, ret, next, kit
v == <<ctx,leader,desc,stop,ret,next,kit>>
Init == ctx="live" /\ leader="up" /\ desc="up" /\ stop="idle" /\ ret=FALSE /\ next=FALSE /\ kit="up"
Cancel == ctx="live" /\ ctx'="done" /\ UNCHANGED <<leader,desc,stop,ret,next,kit>>
ExecKill == ~Fix /\ kit="up" /\ ctx="done" /\ leader="up" /\ leader'="sigkilled" /\ UNCHANGED <<ctx,desc,stop,ret,next,kit>>
Term == kit="up" /\ ctx="done" /\ stop="idle" /\ stop'="grace" /\ UNCHANGED <<ctx,leader,desc,ret,next,kit>>
Graceful == stop="grace" /\ leader="up" /\ leader'="clean" /\ UNCHANGED <<ctx,desc,stop,ret,next,kit>>
Kill == /\ kit="up" /\ stop="grace" /\ stop'="done" /\ desc'="dead"
        /\ leader'=(IF leader="up" THEN "sigkilled-after-grace" ELSE leader) /\ UNCHANGED <<ctx,ret,next,kit>>
Return == /\ ~ret /\ leader#"up" /\ (DescHoldsPipe => desc="dead") /\ (Fix => stop="done")
          /\ ret'=TRUE /\ UNCHANGED <<ctx,leader,desc,stop,next,kit>>
NextRun == ret /\ kit="up" /\ next'=TRUE /\ UNCHANGED <<ctx,leader,desc,stop,ret,kit>>
KitExit == ret /\ kit'="gone" /\ UNCHANGED <<ctx,leader,desc,stop,ret,next>>
Next == Cancel \/ ExecKill \/ Term \/ Graceful \/ Kill \/ Return \/ NextRun \/ KitExit
Spec == Init /\ [][Next]_v
GraceHonoured == leader # "sigkilled"
NoOverlap == next => desc="dead"
NoOrphan == kit="gone" => desc="dead"
====
