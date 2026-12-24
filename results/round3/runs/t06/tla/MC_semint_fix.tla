---- MODULE MC_semint_fix ----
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
c_WatchT == {}
c_MaxWatch == 0
c_Sigint == TRUE
c_MaxRuns == 2
c_Fix == {"sema"}
c_PolicyT == "A" :> "Never" @@ "B" :> "Never"
====
