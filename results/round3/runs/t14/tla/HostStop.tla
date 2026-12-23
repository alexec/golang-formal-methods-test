---- MODULE HostStop ----
\* host.go:35 (CommandContext kills on ctx.Done), 56-62, 65-81. Desc: "holds" stdout pipe or "redirected"
EXTENDS Naturals
CONSTANTS Fixed, Desc, Grace
VARIABLES t, ctx, leader, desc, term, leaderT, run
v == <<t,ctx,leader,desc,term,leaderT,run>>
Init == t=0 /\ ctx=FALSE /\ leader="alive" /\ desc="alive" /\ term=FALSE /\ leaderT=0 /\ run="wait"
Cancel == ~ctx /\ ctx'=TRUE /\ UNCHANGED <<t,leader,desc,term,leaderT,run>>
CmdKill == ~Fixed /\ ctx /\ leader="alive" /\ leader'="sigkilled" /\ leaderT'=t /\ UNCHANGED <<t,ctx,desc,term,run>>
Term == ctx /\ ~term /\ term'=TRUE /\ UNCHANGED <<t,ctx,leader,desc,leaderT,run>>
Tick == ctx /\ term /\ (Fixed \/ leader#"alive") /\ t<Grace /\ t'=t+1 /\ UNCHANGED <<ctx,leader,desc,term,leaderT,run>>
GroupKill == term /\ t=Grace /\ desc="alive" /\ desc'="dead" /\ leader'=(IF leader="alive" THEN "sigkilled" ELSE leader) /\ leaderT'=(IF leader="alive" THEN t ELSE leaderT) /\ UNCHANGED <<t,ctx,term,run>>
Return == run="wait" /\ leader#"alive" /\ (IF Fixed \/ Desc="holds" THEN desc="dead" ELSE TRUE) /\ run'="returned" /\ UNCHANGED <<t,ctx,leader,desc,term,leaderT>>
Next == Cancel \/ CmdKill \/ Term \/ Tick \/ GroupKill \/ Return
Spec == Init /\ [][Next]_v
GraceHonoured == leader="sigkilled" => leaderT>=Grace
NoOrphanAfterRun == run="returned" => desc="dead"
====
