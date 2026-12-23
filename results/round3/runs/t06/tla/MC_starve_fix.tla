---- MODULE MC_starve_fix ----
EXTENDS Sched
c_Tasks == {"P","C"}
c_Edges == {<<"P","C">>}
c_Requested == {"C"}
c_Service == {}
c_NoPorts == {}
c_ReadyProbe == {}
c_LiveProbe == {}
c_Sema == {}
c_RetNil == {}
c_CanFail == {}
c_CanOK == {"P","C"}
c_CanStall == {}
c_Blips == {}
c_WatchT == {}
c_MaxWatch == 0
c_Sigint == FALSE
c_MaxRuns == 3
c_Fix == {"order"}
c_PolicyT == "P" :> "Always" @@ "C" :> "Never"
====
