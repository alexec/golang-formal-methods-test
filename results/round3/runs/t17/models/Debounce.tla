---- MODULE Debounce ----
\* run.go:114-123,164-189: two tasks watch one path; each has its own watcher, the timer map is shared
CONSTANT Fixed
N == {"A","B"}
Key(n) == IF Fixed THEN n ELSE "path"
VARIABLES seen, timer, ran
Init == seen={} /\ timer=[k \in {"A","B","path"} |-> "none"] /\ ran={}
Notify(n) == n \notin seen /\ seen'=seen\cup{n} /\ timer'=[timer EXCEPT ![Key(n)]=n] /\ UNCHANGED ran
Fire(k) == timer[k]#"none" /\ ran'=ran\cup{timer[k]} /\ timer'=[timer EXCEPT ![k]="none"] /\ UNCHANGED seen
Next == (\E n \in N: Notify(n)) \/ (\E k \in DOMAIN timer: Fire(k))
Spec == Init /\ [][Next]_<<seen,timer,ran>>
AllRun == (seen=N /\ \A k \in DOMAIN timer: timer[k]="none") => ran=N
====
