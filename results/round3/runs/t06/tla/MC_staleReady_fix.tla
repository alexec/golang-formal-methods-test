---- MODULE MC_staleReady_fix ----
EXTENDS Sched
c_Tasks == {"S"}
c_Edges == {}
c_Requested == {"S"}
c_Service == {"S"}
c_NoPorts == {}
c_ReadyProbe == {"S"}
c_LiveProbe == {}
c_Sema == {}
c_RetNil == {}
c_CanFail == {}
c_CanOK == {}
c_CanStall == {}
c_Blips == {}
c_WatchT == {"S"}
c_MaxWatch == 1
c_Sigint == FALSE
c_MaxRuns == 2
c_Fix == {"probeend"}
c_PolicyT == "S" :> "Always"
====
