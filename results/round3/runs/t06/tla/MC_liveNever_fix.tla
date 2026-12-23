---- MODULE MC_liveNever_fix ----
EXTENDS Sched
c_Tasks == {"S","L"}
c_Edges == {}
c_Requested == {"S","L"}
c_Service == {"S"}
c_NoPorts == {}
c_ReadyProbe == {"S"}
c_LiveProbe == {"S"}
c_Sema == {}
c_RetNil == {}
c_CanFail == {}
c_CanOK == {}
c_CanStall == {}
c_Blips == {}
c_WatchT == {}
c_MaxWatch == 0
c_Sigint == FALSE
c_MaxRuns == 2
c_Fix == {"live"}
c_PolicyT == "S" :> "Never" @@ "L" :> "Never"
====
