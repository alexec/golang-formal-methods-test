---- MODULE Debounce ----
\* run.go:162-181
CONSTANT Fixed
VARIABLES timer, dirMade, wrote, watched
v == <<timer,dirMade,wrote,watched>>
Init == timer="none" /\ dirMade=FALSE /\ wrote=FALSE /\ watched=FALSE
Mkdir == ~dirMade /\ dirMade'=TRUE /\ timer'="add" /\ watched'=Fixed /\ UNCHANGED wrote
Write == ~wrote /\ wrote'=TRUE /\ timer'="run" /\ UNCHANGED <<dirMade,watched>>
Fire == timer#"none" /\ timer'="none" /\ watched'=(watched \/ timer="add") /\ UNCHANGED <<dirMade,wrote>>
Next == Mkdir \/ Write \/ Fire
Spec == Init /\ [][Next]_v
NewDirWatched == dirMade /\ timer="none" => watched
====
