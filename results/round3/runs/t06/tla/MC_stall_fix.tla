---- MODULE MC_stall_fix ----
EXTENDS Sched
c_Tasks == {"S","J","C"}
c_Edges == {<<"S","C">>,<<"J","C">>}
c_Requested == {"C"}
c_Service == {"S"}
c_NoPorts == {}
c_ReadyProbe == {"S"}
c_LiveProbe == {}
c_Sema == {}
c_RetNil == {}
c_CanFail == {}
c_CanOK == {"J","C"}
c_CanStall == {"S"}
c_Blips == {}
c_WatchT == {}
c_MaxWatch == 0
c_Sigint == FALSE
c_MaxRuns == 2
c_Fix == {"stall"}
c_PolicyT == "S" :> "Always" @@ "J" :> "Never" @@ "C" :> "Never"
====
