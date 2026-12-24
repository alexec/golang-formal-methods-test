------------------------------- MODULE Watcher -------------------------------
(* run.go:152-181 reads watcher.Events only. fsnotify's single reader goroutine
   sends errors on the unbuffered Errors channel (backend_inotify.go:177-184),
   and deletes the watch of a file whose inode is unlinked (448-451).
   A save is "inplace" (IN_MODIFY) or "rename" (temp file renamed over). *)
EXTENDS Integers
CONSTANTS Saves, Rename, Overflow, ReadErrors
VARIABLES left, reader, watched, pend, reruns, ov
vars == <<left,reader,watched,pend,reruns,ov>>
Init == left=Saves /\ reader="run" /\ watched=TRUE /\ pend=0 /\ reruns=0 /\ ov=Overflow
Save == /\ left>0 /\ pend=0 /\ reader="run"
  /\ left'=left-1
  \* rename: the old inode is gone; Remove events are ignored by run.go
  /\ watched'=(watched /\ ~Rename)
  /\ pend'=(IF watched /\ ~Rename THEN 1 ELSE 0)
  /\ UNCHANGED <<reader,reruns,ov>>
Ovf == ov /\ ov'=FALSE /\ reader'=(IF ReadErrors THEN "run" ELSE "blocked-on-Errors") /\ UNCHANGED <<left,watched,pend,reruns>>
Deliver == reader="run" /\ pend>0 /\ pend'=0 /\ reruns'=reruns+1 /\ UNCHANGED <<left,reader,watched,ov>>
Next == Save \/ Ovf \/ Deliver
Spec == Init /\ [][Next]_vars
ReaderLives == reader="run"
Seen == (pend=0) => reruns = Saves-left
=============================================================================
