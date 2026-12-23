---- MODULE Loops ----
\* Three small blocking patterns.
\* K8s: kubernetes.go:242-248; Stream: server.go:72-78; Watch: run.go:160-185 with fsnotify sendError.
EXTENDS Naturals
CONSTANTS Fixed, Nodes, StreamCap
VARIABLES k8s, ctx, sent, stream, reader, dirty, seen
vars == <<k8s,ctx,sent,stream,reader,dirty,seen>>
Init == k8s="waitDelete" /\ ctx="live" /\ sent=0 /\ stream="load" /\ reader="ok" /\ dirty=FALSE /\ seen=FALSE
Cancel == ctx="live" /\ ctx'="done" /\ UNCHANGED <<k8s,sent,stream,reader,dirty,seen>>
\* Get with a done ctx returns context.Canceled, never NotFound
K8s == k8s="waitDelete" /\ k8s'=(IF ctx="done" /\ Fixed THEN "returned" ELSE k8s) /\ UNCHANGED <<ctx,sent,stream,reader,dirty,seen>>
Load == /\ stream="load" /\ IF sent=Nodes THEN stream'="serving" /\ sent'=sent
                            ELSE (Fixed \/ sent<StreamCap) /\ sent'=sent+1 /\ stream'=stream
        /\ UNCHANGED <<k8s,ctx,reader,dirty,seen>>
Overflow == reader="ok" /\ ~dirty /\ reader'="sendError" /\ UNCHANGED <<k8s,ctx,sent,stream,dirty,seen>>
DrainErr == Fixed /\ reader="sendError" /\ reader'="ok" /\ UNCHANGED <<k8s,ctx,sent,stream,dirty,seen>>
Save == ~dirty /\ dirty'=TRUE /\ UNCHANGED <<k8s,ctx,sent,stream,reader,seen>>
ReadEv == dirty /\ reader="ok" /\ seen'=TRUE /\ UNCHANGED <<k8s,ctx,sent,stream,reader,dirty>>
Next == Cancel \/ K8s \/ Load \/ Overflow \/ DrainErr \/ Save \/ ReadEv
Spec == Init /\ [][Next]_vars /\ WF_vars(K8s) /\ WF_vars(Load) /\ WF_vars(DrainErr) /\ WF_vars(ReadEv)
K8sStops == (ctx="done") ~> (k8s="returned")
StreamServes == <>(stream="serving")
ChangeSeen == dirty ~> seen
====
