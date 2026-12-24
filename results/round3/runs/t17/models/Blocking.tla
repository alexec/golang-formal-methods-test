---- MODULE Blocking ----
\* three places where one goroutine waits for something that never comes
EXTENDS Naturals
CONSTANTS Kind, N, Fixed
VARIABLES i, pc
Cap == IF Fixed THEN N ELSE IF Kind="sse" THEN 100 ELSE 0
\* sse: server.go:72-77, N nodes sent to a chan of 100 before the reader loop starts
\* watcherr: run.go:164-189 never receives watcher.Errors (unbuffered); fsnotify blocks in sendError
\* http: probe.go:31 http.Get without a timeout; the server accepts but never answers
Init == i=0 /\ pc="send"
Send == pc="send" /\ i<N /\ i<Cap /\ i'=i+1 /\ UNCHANGED pc
Go == pc="send" /\ i=N /\ pc'="reading" /\ UNCHANGED i
Next == Send \/ Go
Spec == Init /\ [][Next]_<<i,pc>> /\ WF_<<i,pc>>(Next)
Progress == <>(pc="reading")
====
