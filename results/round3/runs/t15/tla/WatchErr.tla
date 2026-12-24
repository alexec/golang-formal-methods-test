------------------------------- MODULE WatchErr -------------------------------
\* run.go:155-187 never reads watcher.Errors; fsnotify backend_inotify.go:177-184,435 blocks on it.
CONSTANT Fix
VARIABLES reader, edit, seen
vars == <<reader,edit,seen>>
Init == reader="read" /\ edit=FALSE /\ seen=FALSE
Overflow == reader="read" /\ ~edit /\ reader'="sendError" /\ UNCHANGED <<edit,seen>>
RecvErr == Fix /\ reader="sendError" /\ reader'="read" /\ UNCHANGED <<edit,seen>>
Edit == ~edit /\ edit'=TRUE /\ UNCHANGED <<reader,seen>>
Event == reader="read" /\ edit /\ ~seen /\ seen'=TRUE /\ UNCHANGED <<reader,edit>>
Next == Overflow\/RecvErr\/Edit\/Event
Spec == Init /\ [][Next]_vars /\ WF_vars(RecvErr) /\ WF_vars(Event)
Delivered == edit ~> seen
=============================================================================
