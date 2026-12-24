---- MODULE MC_staleFail_fix ----
EXTENDS Sched
c_Tasks == {"S","L"}
c_Edges == {}
c_Requested == {"S","L"}
c_Service == {"S"}
c_NoPorts == {}
c_ReadyProbe == {"S"}
c_LiveProbe == {}
c_Sema == {}
c_RetNil == {}
c_CanFail == {}
c_CanOK == {"S"}
c_CanStall == {}
c_Blips == {}
c_WatchT == {}
c_MaxWatch == 0
c_Sigint == FALSE
c_MaxRuns == 2
c_Fix == {"probeend"}
c_PolicyT == "S" :> "Never" @@ "L" :> "Never"
====
