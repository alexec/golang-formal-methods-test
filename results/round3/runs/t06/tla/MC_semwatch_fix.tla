---- MODULE MC_semwatch_fix ----
EXTENDS Sched
c_Tasks == {"A","B"}
c_Edges == {}
c_Requested == {"A","B"}
c_Service == {}
c_NoPorts == {}
c_ReadyProbe == {}
c_LiveProbe == {}
c_Sema == {"A","B"}
c_RetNil == {}
c_CanFail == {}
c_CanOK == {"A","B"}
c_CanStall == {}
c_Blips == {}
c_WatchT == {"B"}
c_MaxWatch == 1
c_Sigint == FALSE
c_MaxRuns == 2
c_Fix == {"sema"}
c_PolicyT == "A" :> "Never" @@ "B" :> "Never"
====
