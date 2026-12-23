---- MODULE MC_gen_fix ----
EXTENDS Sched
c_Tasks == {"P","Q","C"}
c_Edges == {<<"P","C">>,<<"Q","C">>}
c_Requested == {"C"}
c_Service == {}
c_NoPorts == {}
c_ReadyProbe == {}
c_LiveProbe == {}
c_Sema == {}
c_RetNil == {}
c_CanFail == {}
c_CanOK == {"P","Q","C"}
c_CanStall == {}
c_Blips == {}
c_WatchT == {}
c_MaxWatch == 0
c_Sigint == FALSE
c_MaxRuns == 2
c_Fix == {"gen"}
c_PolicyT == "P" :> "Never" @@ "Q" :> "Never" @@ "C" :> "Never"
====
