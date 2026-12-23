---- MODULE MC_blip_fix ----
EXTENDS Sched
c_Tasks == {"S","C"}
c_Edges == {<<"S","C">>}
c_Requested == {"C"}
c_Service == {"S"}
c_NoPorts == {}
c_ReadyProbe == {"S"}
c_LiveProbe == {}
c_Sema == {}
c_RetNil == {}
c_CanFail == {}
c_CanOK == {"C"}
c_CanStall == {}
c_Blips == {"S"}
c_WatchT == {}
c_MaxWatch == 0
c_Sigint == FALSE
c_MaxRuns == 2
c_Fix == {"blip"}
c_PolicyT == "S" :> "Always" @@ "C" :> "Never"
====
