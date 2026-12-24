---------------------------- MODULE Kit ----------------------------
(* The model of the workflow engine. Each behaviour replays one recorded trace of the real
   code (KitData.Scen) against the model state; an event that the model does not allow adds
   the name of the broken rule to `bad`. The behaviour with s = 0 checks the tables of
   KitData against the operators and values in this module and in KitExpect. *)
EXTENDS Integers, Sequences, FiniteSets, TLC, KitData, KitExpect

VARIABLES s, i, st, bad
vars == <<s, i, st, bad>>

C == Scen[s]
T == C.tasks
Parents(t) == IF t \in DOMAIN C.deps THEN C.deps[t] ELSE {}
RECURSIVE Up(_)
Up(S) == LET N == S \cup UNION {Parents(t) : t \in S} IN IF N = S THEN S ELSE Up(N)
RECURSIVE Down(_)
Down(S) == LET N == S \cup {t \in T : Parents(t) \cap S # {}} IN IF N = S THEN S ELSE Down(N)
Wanted == Up(C.req)

Fresh == [runs |-> [t \in T |-> 0],     \* starts seen
          toks |-> [t \in T |-> 1],     \* starts that the model still allows
          done |-> [t \in T |-> FALSE], \* the last run ended with code 0
          failed |-> {},                \* tasks with a failed run and policy Never
          live |-> {},                  \* tasks whose script is between S and E
          oks |-> [t \in T |-> 0], up |-> {}, \* probe results in a row; services that were ready
          fails |-> [t \in T |-> 0],
          cancelled |-> FALSE, late |-> {}, returned |-> FALSE,
          hooks |-> <<>>, seen |-> {}, named |-> {}, nil |-> FALSE,
          everOk |-> {}, everBad |-> {}, titles |-> {}]

(* May the children of p start? A service without a probe is up as soon as it runs; its own
   script can log its start a little later than the child does, so nothing is required of it. *)
Open(p) == \/ p \in C.skip
           \/ IF p \in C.service THEN C.probed[p] = 0 \/ p \in st.up ELSE st.done[p]

Holders(t) == {u \in st.live \ {t} : C.mutex[u] # "" /\ C.mutex[u] = C.mutex[t]}
Seated(t) == {u \in st.live \ {t} : C.sem[u] # "" /\ C.sem[u] = C.sem[t]}

Give(tk, S) == [t \in T |-> IF t \in S THEN tk[t] + 1 ELSE tk[t]]

(* ---- the broken rules, if any, of event e in state st *)
If(c, name) == IF c THEN {name} ELSE {}

BadStart(e) == LET t == e.t IN
     If(C.invalid, "a task of an invalid workflow started")
  \cup If(t \notin Wanted, "a task that nobody requested started")
  \cup If(t \in C.skip, "a skipped task started")
  \cup If(\E p \in Parents(t) : ~Open(p), "a task started before its dependency was done or ready")
  \cup If(e.v = "alive", "two instances of one task ran at once")
  \cup If(Holders(t) # {}, "two holders of one mutex ran at once")
  \cup If(C.sem[t] # "" /\ Cardinality(Seated(t)) >= C.seats, "more tasks ran than the semaphore has seats")
  \cup If(~C.loose /\ st.toks[t] <= 0, "a task ran again without a reason")
  \cup If(t \in st.late, "a blocked task started after the shutdown")
  \cup If(st.returned, "a task started after the return")

HookDue(h) == CASE h.owner = "" /\ h.on = "fail" -> st.failed # {}
                [] h.owner = "" /\ h.on = "ok"   -> st.failed = {} /\ ~st.cancelled /\ \A t \in C.req : t \in C.skip \/ st.done[t]
                [] h.on = "fail" -> h.owner \in st.everBad
                [] OTHER -> h.owner \in st.everOk
BadHook(e) == If(\A h \in C.hooks : h.h = e.t => ~HookDue(h), "a lifecycle hook ran without its cause")
  \cup If(\E j \in 1..Len(st.hooks) : st.hooks[j] = e.t, "a lifecycle hook ran twice")
  \cup If(st.returned, "a lifecycle hook ran after the return")

BadPhase(e) == LET t == e.t IN
     If(e.v \notin {"pending","waiting","starting","running","stalled","succeeded","failed","cancelled","skipped"}, "unknown phase")
  \cup If(e.v = "succeeded" /\ t \notin st.everOk, "phase succeeded before a success")
  \cup If(e.v = "failed" /\ t \notin st.everBad, "phase failed without a failure")
  \cup If(e.v = "skipped" /\ t \notin C.skip, "phase skipped for a task that is not skipped")
  \cup If(e.v = "stalled" /\ t \notin C.stall, "phase stalled for a task that is not stalled")
  \cup If(e.v = "starting" /\ (C.probed[t] = 0 \/ t \notin C.service), "phase starting for a task without ports")
  \cup If(e.v = "running" /\ C.probed[t] > 0 /\ t \notin st.up, "phase running before the service was ready")
  \cup If(e.v = "cancelled" /\ ~st.cancelled /\ t \notin C.service, "phase cancelled without a cancel")

BadReturn(e) ==
  IF C.invalid THEN If(e.v = "nil", "an invalid workflow was accepted")
  ELSE If(e.v = "nil" /\ st.failed # {}, "a failure was not reported")
  \cup If(e.v = "err" /\ st.failed = {}, "an error was returned without a failed task")
  \cup If(~st.cancelled /\ st.failed = {} /\ \E t \in Wanted : t \in T /\ ~Open(t), "the return came before the requested tasks were done")
  \cup If(\E h \in C.hooks : HookDue(h) /\ \A j \in 1..Len(st.hooks) : st.hooks[j] # h.h, "a lifecycle hook did not run to its end")

Bad(e) == CASE e.k = "S" -> BadStart(e)
            [] e.k = "E" -> If(e.t \notin st.live, "a run ended that did not run")
            [] e.k = "H" -> BadHook(e)
            [] e.k = "PH" -> IF e.t \in T THEN BadPhase(e) ELSE {"the UI shows a task that is not in the graph"}
            [] e.k = "R" -> BadReturn(e)
            [] e.k = "L" -> {"a process was left alive after the return"}
            [] e.k = "X" -> {"the engine crashed or did not return"}
            [] e.k = "TO" -> {"an expected event did not happen in time"}
            [] e.k = "K" -> If(st.fails[e.t] < C.killAt[e.t], "a probe stopped a task before its failure threshold")
            [] e.k = "GRACE" -> If(e.n < 4900, "the termination grace period was cut short")
            [] e.k = "T" -> If(~st.cancelled, "a task was terminated without a cancel")
            [] OTHER -> {}

(* ---- the model state after event e *)
Step(e) == LET t == e.t
               x == [st EXCEPT !.seen = @ \cup {e.k \o " " \o t}] IN
  CASE e.k = "S" -> [x EXCEPT !.runs[t] = @ + 1, !.done[t] = FALSE, !.live = @ \cup {t}, !.up = @ \ {t},
                      !.oks[t] = 0, !.fails[t] = 0, !.toks[t] = @ - 1]
    [] e.k = "E" /\ e.v = "0" -> [x EXCEPT !.live = @ \ {t}, !.done[t] = TRUE, !.everOk = @ \cup {t},
                      !.toks = IF C.policy[t] = "Always" THEN Give(@, Down({t})) ELSE @]
    [] e.k = "E" -> [x EXCEPT !.live = @ \ {t}, !.everBad = @ \cup {t},
                      !.failed = IF C.policy[t] = "Never" THEN @ \cup {t} ELSE @,
                      !.toks = IF C.policy[t] = "Never" THEN @ ELSE Give(@, Down({t}))]
    [] e.k = "W" -> [x EXCEPT !.toks = Give(Give(@, Down({t})), Down({t}))]
    [] e.k = "P" /\ e.v = "ok" -> [x EXCEPT !.oks[t] = @ + 1, !.fails[t] = 0,
                      !.up = IF C.probed[t] > 0 /\ st.oks[t] + 1 >= C.probed[t] THEN @ \cup {t} ELSE @]
    [] e.k = "P" -> [x EXCEPT !.fails[t] = @ + 1, !.oks[t] = 0]
    [] e.k = "C" -> [x EXCEPT !.cancelled = TRUE,
                      !.late = {u \in T : st.runs[u] = 0 /\ ((\E p \in Parents(u) : ~Open(p)) \/ Holders(u) # {})}]
    [] e.k = "H" -> [x EXCEPT !.hooks = Append(@, t)]
    [] e.k = "R" -> [x EXCEPT !.returned = TRUE, !.nil = e.v = "nil"]
    [] e.k = "F" -> [x EXCEPT !.named = @ \cup {t}]
    [] e.k = "TITLE" -> [x EXCEPT !.titles = @ \cup {<<t, e.n>>}]
    [] OTHER -> x

(* ---- what must have happened when the trace ends *)
BadEnd == If("R x" \notin st.seen, "the engine did not return")
  \cup If(~(C.must \subseteq st.seen), "an expected event is missing")
  \cup If(~C.invalid /\ ~(st.failed \subseteq st.named), "the error does not name the failed task")
  \cup If(C.title # "" /\ ~\E x \in st.titles : x[1] = C.title, "the terminal title never showed the result")
  \cup If(C.title # "" /\ \A x \in st.titles : x[2] = 0, "the terminal bell did not ring")

(* ---- the tables *)
FirstEq(w) == IF \E j \in 1..Len(w) : w[j] = "=" THEN (CHOOSE j \in 1..Len(w) : w[j] = "=" /\ \A m \in 1..(j-1) : w[m] # "=") - 1 ELSE -1
RECURSIVE Reach(_, _)
Reach(S, G) == LET N == S \cup {e[2] : e \in {x \in G : x[1] \in S}} IN IF N = S THEN S ELSE Reach(N, G)
Cyclic(G) == \E n \in 0..2 : n \in Reach({e[2] : e \in {x \in G : x[1] = n}}, G)
Type(k) == IF k.type # "" THEN k.type ELSE IF k.ports \/ k.live \/ k.ready THEN "Service" ELSE "Job"
Policy(k) == IF k.policy # "" THEN k.policy ELSE IF Type(k) = "Service" THEN "Always" ELSE "Never"
Ready(k) == IF k.ready THEN 2 ELSE IF k.ports THEN 8080 ELSE 0
MaySkip(r) == /\ r[3] # 0 \/ r[4] # 0
              /\ r[3] # 1 /\ r[4] # 1
              /\ \A a \in {r[1], r[2]} \ {0, 1}, b \in {r[3], r[4]} \ {0} : b > a
Valid(r) == ~(r[1] /\ r[2]) /\ ~(r[4] /\ (r[1] \/ r[2] \/ r[3]))
All(q, n) == Len(q) = n

TableBad ==
  IF TablesDied # "" THEN {"the table run crashed or did not return"} ELSE
     If(~All(Graphs, 512) \/ \E j \in 1..Len(Graphs) : Graphs[j][2] # IF Cyclic(Graphs[j][1]) THEN "err" ELSE "ok", "dependency cycles are not refused exactly")
  \cup If(~All(Splits, 121) \/ \E j \in 1..Len(Splits) : Splits[j][2] # FirstEq(Splits[j][1]) \/ ~Splits[j][3], "NAME=value is split wrongly")
  \cup {"wrong default of a task: " \o ToString(Kinds[j]) : j \in {m \in 1..Len(Kinds) : LET k == Kinds[m] IN
          k.gotType # Type(k) \/ k.gotPolicy # Policy(k) \/ k.gotReady # Ready(k) \/ k.gotLive # k.live}}
  \cup If(~All(Kinds, 96), "task kinds are missing")
  \cup {"wrong skip decision: " \o ToString(Skips[j]) : j \in {m \in 1..Len(Skips) : Skips[m][5] # MaySkip(Skips[m])}}
  \cup If(~All(Skips, 256), "skip decisions are missing")
  \cup {"wrong validation: " \o ToString(Valids[j]) : j \in {m \in 1..Len(Valids) : Valids[m][5] # Valid(Valids[m])}}
  \cup If(~All(Valids, 16), "validations are missing")
  \cup {"wrong result: " \o ToString(Expect[j]) : j \in {m \in 1..Len(Expect) : \A n \in 1..Len(Obs) : Obs[n] # Expect[m]}}

Init == /\ s \in 0..Len(Scen) /\ i = 1 /\ bad = {}
        /\ st = IF s = 0 THEN <<>> ELSE Fresh
(* TLC prints this line for each broken rule *)
Tell(e, x) == x = {} \/ PrintT(<<"BROKEN", IF s = 0 THEN "tables" ELSE C.name, e, x>>)
Next == /\ bad = {}
        /\ \/ /\ s = 0 /\ i = 1 /\ i' = 2 /\ bad' = TableBad /\ UNCHANGED <<s, st>>
              /\ Tell("results", bad')
           \/ /\ s > 0 /\ i <= Len(C.trace) /\ i' = i + 1 /\ UNCHANGED s
              /\ bad' = Bad(C.trace[i])
              /\ st' = IF bad' = {} THEN Step(C.trace[i]) ELSE st
              /\ Tell(<<i, C.trace[i]>>, bad')
           \/ /\ s > 0 /\ i = Len(C.trace) + 1 /\ i' = i + 1 /\ UNCHANGED <<s, st>>
              /\ bad' = BadEnd
              /\ Tell("end", bad')
Spec == Init /\ [][Next]_vars

TraceAllowed == bad = {}
=====================================================================
