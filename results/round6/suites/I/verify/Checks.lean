/-
Bounded checks. Lean runs the model that go2lean made from the CURRENT Go code
on many inputs and compares the result with the intended behaviour. The
functions x... are the parts of RunSubgraph and probeLoop (tool/extract.go).
A line "VIOLATION" is a finding; any other error means "could not run".
-/
import internal.internal_gen
import internal.types.types_gen

open Go2Lean
namespace internal.checks
open internal internal.types

def g (x : String) : GoString :=
  if h : x.toUTF8.data.size < 2 ^ 63 then ⟨x.toUTF8.data, h⟩ else default
def str (x : GoString) : String := String.fromUTF8! ⟨x.data⟩
def sl {α} (l : List α) : Slice α := if h : l.length < 2 ^ 63 then Slice.ofList l h else default
def strs (x : Slice GoString) : List String := x.data.toList.map str
def aMap (l : List (String × Int64)) : GoMap GoString Int64 := GoMap.ofList (l.map fun (a, b) => (g a, b))
def anErr : Option Err := some (.new none (g "boom"))
def e? (b : Bool) : Option Err := if b then anErr else none

/-- The result of a call, or `none` if the Go code panics. -/
def ok? {α} (x : GoM α) : Option α := match x with | .ok a => some a | .error _ => none

def bools := [false, true]

/-- Prints at most three failing inputs of a check. -/
def report (name : String) (fails : List String) (n : Nat) : IO Unit := do
  for f in fails.take 3 do IO.println s!"VIOLATION {name}: {f}"
  if fails.isEmpty then IO.println s!"ok {name}: {n} cases"

/-- `cases` gives (description, holds). -/
def check (name : String) (cases : List (String × Bool)) : IO Unit :=
  report name ((cases.filter (! ·.2)).map (·.1)) cases.length

def eq {α} [BEq α] [ToString α] (d : String) (got : Option α) (want : α) : String × Bool :=
  (s!"{d}: got {match got with | some x => toString x | none => "a panic"}, want {want}", got == some want)

/-- The trace: a tag "status", "hook", "child", "event" or "callback" takes the next entry. -/
def join : List String → List String
  | [] => []
  | a :: b :: t => if ["status", "hook", "child", "event", "callback"].contains a then (a ++ ":" ++ b) :: join t
                   else a :: join (b :: t)
  | [a] => [a]
def trace (x : GoM (Slice GoString)) : List String := match ok? x with | some a => join (strs a) | none => ["PANIC"]
def pos (t : List String) (x : String) : Nat := t.findIdx (· == x)
/-- `a` and `b` are in the trace, and the first `a` is before the first `b`. -/
def before (t : List String) (a b : String) : Bool := t.contains a && t.contains b && pos t a < pos t b
def statuses (t : List String) := t.filter (·.startsWith "status:")
def hooks (t : List String) := t.filter fun x => x.startsWith "hook:" && x != "hook:"

/-! ## Values -/

structure N where
  name : String
  phase : String
  type : String := ""
  policy : String := ""
  ports : Nat := 0
  gen : Int64 := 0
  deriving Repr, Inhabited
def N.isService (n : N) : Bool := n.type == "Service" || (n.type == "" && n.ports > 0)
def N.pol (n : N) : String := if n.policy != "" then n.policy else if n.isService then "Always" else "Never"
def N.task (n : N) : Task :=
  { «Type» := g n.type, RestartPolicy := g n.policy, Ports := sl (List.replicate n.ports { ContainerPort := 80 }) }
def N.node (n : N) : Option TaskNode := some { Name := g n.name, Task := n.task, Phase := g n.phase, gen := n.gen }
def N.up (n : N) : Bool := ["succeeded", "skipped"].contains n.phase || (["running", "stalled"].contains n.phase && n.isService)
def nodes (l : List N) : Slice (Option TaskNode) := sl (l.map N.node)

def phases := ["pending", "waiting", "starting", "running", "stalled", "succeeded", "failed", "cancelled", "skipped"]
def policies := ["", "Never", "Always", "OnFailure"]
def kinds : List (String × Nat) := [("", 0), ("", 1), ("Job", 0), ("Job", 1), ("Service", 0), ("Service", 1)]

/-! ## The event loop -/

def poisonNodes (name : String) : List N :=
  phases.flatMap fun p => [("Job", 0), ("", 1)].flatMap fun (t, k) => policies.map fun r => { name, phase := p, type := t, ports := k, policy := r }

def poisonCase (names : List String) (ns : List N) (all : Bool) : String × Bool :=
  let open_ := names.filter fun x => ! ns.any fun n => n.name == x && n.up && n.pol != "Always"
  let rest := names.filter fun x => ! ns.any fun n => n.name == x && n.up
  let bad := ns.any fun n => n.phase == "failed" && n.pol == "Never"
  let done := open_.isEmpty
  let got := ok? (xPoison (sl (names.map g)) (nodes ns) all false)
  let good := match got with
    | none => false
    | some (stop, all', compl) => stop == (bad || done) && compl == done && (done || all' == rest.isEmpty)
  (s!"requested {names}, tasks {ns.map fun n => (n.name, n.phase, n.type, n.pol)}, allRunning {all}: (exit, allRunning, completed) = {got}", good)

#eval check "poison pill: when kit exits or is ready" <|
  (poisonNodes "a").flatMap fun a => bools.flatMap fun all =>
    [poisonCase ["a"] [a] all] ++
    ((poisonNodes "b").filter fun b => b.policy != "OnFailure" && !["waiting", "pending", "cancelled"].contains b.phase).flatMap fun b =>
      [poisonCase ["a"] [b, a] all, poisonCase ["a", "b"] [a, b] all]

#eval check "event: blocked, fresh and start of a task" <|
  let parents : List N := phases.flatMap fun p => [("Job", 0), ("", 1), ("Service", 0)].flatMap fun (t, k) =>
    [{ name := "p", phase := p, type := t, ports := k, gen := 2 }]
  let q : List (List N) := [[], [{ name := "q", phase := "succeeded", gen := 1 }], [{ name := "q", phase := "running", gen := 1 }]]
  let seens : List (Option (List (String × Int64))) := [none, some [("p", 1), ("q", 1)], some [("p", 2), ("q", 1)], some [("p", 2), ("q", 0)]]
  ([] :: parents.map fun p => [p]).flatMap fun ps => q.flatMap fun qs => bools.flatMap fun rev => bools.flatMap fun child => seens.map fun seen =>
    let ps := if rev then (ps ++ qs).reverse else ps ++ qs
    let me : N := { name := "me", phase := "pending" }
    let t := trace (xEvent (g "me") child (sl (ps.map (g ·.name))) (nodes (me :: ps)) (aMap (seen.getD [])) seen.isSome)
    let fresh := match seen with
      | none => true
      | some s => ps.any fun p => p.gen > ((s.find? (·.1 == p.name)).map (·.2)).getD 0
    let start := ps.all N.up && (!child || fresh)
    (s!"parents {ps.map fun p => (p.name, p.phase, p.type, p.gen)}, child event {child}, last gens {seen}: {t}",
      if start then before t "node.doCancel" "start" && before t "node.doCancel" "node.setCancel" && before t "node.setCancel" "start" && before t "wg.Add" "start" &&
        t.contains "record" && (t.filter (· == "start")).length == 1
      else !t.contains "PANIC" && !t.contains "start" && !t.contains "record" && !t.contains "node.doCancel" && !t.contains "wg.Add")

#eval check "shutdown: the result and the graph hook" <|
  phases.flatMap fun a => phases.flatMap fun b => bools.map fun c =>
    let got := ok? (xShutdown (nodes [{ name := "a", phase := a }, { name := "b", phase := b }]) c (g "S") (g "F"))
    let want := if a == "failed" || b == "failed" then ("F", true) else if c then ("S", false) else ("", false)
    eq s!"phases {a}, {b}, completed {c}: (hook, error)" (got.map fun (h, e) => (str h, e)) want

/-! ## One run of a task -/

#eval check "run: the order of status, run, hook, restart and children" <|
  kinds.flatMap fun (ty, ports) => policies.flatMap fun pol => bools.flatMap fun locks => bools.flatMap fun probe =>
  [(true, false), (false, true), (false, false)].flatMap fun (skip, inSkip) => bools.flatMap fun c0 => bools.flatMap fun c =>
  bools.flatMap fun acq => bools.flatMap fun cre => bools.map fun rerr =>
    let n : N := { name := "me", phase := "pending", type := ty, ports, policy := pol }
    let pr : Option Probe := if probe then some {} else none
    let svc := n.isService || (ty == "" && probe)
    let pol' := if pol != "" then pol else if svc then "Always" else "Never"
    let lock := if locks then g "m" else default
    let task := { n.task with ReadinessProbe := pr, Mutex := lock, Semaphore := lock, Lifecycle := some { OnSuccess := g "S", OnFailure := g "F" } }
    let t := trace (xRun (some { Name := g "me", Task := task }) (sl (if inSkip then [g "me"] else [g "other"])) skip false (probe || ports > 0) c0 c (e? acq) (e? cre) (e? rerr))
    let none_ (l : List String) := l.all fun x => !t.contains x
    let count (x : String) := (t.filter (· == x)).length
    let st := statuses t
    let last := st.getLast?
    let pre := t.takeWhile (· != "RUN")
    let post := t.dropWhile (· != "RUN")
    let tidy := !t.contains "PANIC" && before t "node.mu.Lock" "defer node.mu.Unlock" && ["defer cancel", "defer pill", "defer wg.Done"].all t.contains
    let good :=
      if c0 then st.isEmpty && none_ ["RUN", "queueChildren", "restart"] && (hooks t).isEmpty
      else if skip || inSkip then last == some "status:skipped" && count "queueChildren" == 1 && none_ ["RUN", "restart", "mu.Lock"] && (hooks t).isEmpty
      else if locks && acq then none_ ["RUN", "restart", "queueChildren", "defer sema.Release"] && (hooks t).isEmpty
      else (!locks || (before pre "mu.Lock" "defer mu.Unlock" && pre.contains "defer sema.Release")) &&
        (locks || none_ ["mu.Lock", "defer mu.Unlock", "defer sema.Release"]) &&
        (if cre then last == some "status:failed" && !t.contains "RUN" && (hooks t).isEmpty
         else count "RUN" == 1 &&
          st.head? == some "status:waiting" &&
          -- before the process starts
          (if svc then
            (if ports > 0 then (statuses pre).getLast? == some "status:starting" && !pre.contains "queueChildren"
             else (statuses pre).getLast? == some "status:running" && before pre "status:running" "queueChildren")
           else (statuses pre).getLast? == some "status:running" && !pre.contains "queueChildren") &&
          pre.contains "go probeLoop" == (probe || ports > 0) &&
          -- after the process ends
          (if c then statuses post == ["status:cancelled"] && (hooks post).isEmpty && !post.contains "restart" && !post.contains "queueChildren"
           else if rerr then statuses post == ["status:failed"] && hooks post == ["hook:F"] && before post "status:failed" "hook:F" &&
              post.contains "restart" == (pol' != "Never") && !post.contains "queueChildren"
           else statuses post == ["status:succeeded"] && hooks post == ["hook:S"] && before post "status:succeeded" "hook:S" &&
              post.contains "restart" == (pol' == "Always") && (post.filter (· == "queueChildren")).length == 1 && before post "status:succeeded" "queueChildren"))
    (s!"type {ty}, ports {ports}, restartPolicy {pol}, locks {locks}, probe {probe}, skip {skip || inSkip}, cancelled before/after {c0}/{c}, errors of semaphore/log/run {acq}/{cre}/{rerr}: {t}", tidy && good)

#eval check "setNodeStatus" <| phases.map fun p =>
  let t := trace (xStatus (g p) (g "m"))
  (s!"{p}: {t}", before t ("status:" ++ p) "pill" && before t ("status:" ++ p) "sendStatus" && (statuses t).length == 1)

#eval check "queueChildren" <| [[], ["a"], ["a", "x"], ["x", "a"], ["a", "b"], ["x"]].map fun cs =>
  let t := trace (xQueue (sl (cs.map g)) (GoMap.ofList [(g "a", true), (g "b", true), (g "c", true)]))
  (s!"children {cs} with a, b, c in the subgraph: {t}",
    t.head? == some "node.nextGen" && (t.filter (· == "node.nextGen")).length == 1 && t.filter (·.startsWith "child:") == (cs.filter (· != "x")).map ("child:" ++ ·))

#eval check "readiness and liveness callbacks" <|
  let r := trace (xReadiness true none); let r' := trace (xReadiness false anErr)
  let l := trace (xLiveness true none); let l' := trace (xLiveness false anErr)
  [(s!"ready: {r}", before r "status:running" "queueChildren" && (statuses r).length == 1 && !r.contains "cancel"),
   (s!"not ready: {r'}", statuses r' == ["status:failed"] && r'.contains "cancel" && !r'.contains "queueChildren"),
   (s!"live: {l}", (statuses l).isEmpty && !l.contains "cancel"),
   (s!"not live: {l'}", statuses l' == ["status:failed"] && l'.contains "cancel")]

#eval check "restart" <|
  let n : N := { name := "me", phase := "failed" }
  let t := trace (xRestart n.node); let c := trace (xRestartCancelled n.node)
  [(s!"after the delay: {t}", t.contains "event:me"), (s!"cancelled in the delay: {c}", !(c.any (·.startsWith "event:")))]

/-! ## The graph of the tasks -/

/-- All graphs with the nodes a, b, c (with self loops), as lists of (parent, child). -/
def graphs : List (List (String × String)) :=
  let all := ["a", "b", "c"].flatMap fun x => ["a", "b", "c"].map fun y => (x, y)
  (List.range 512).map fun k => (all.zipIdx.filter fun (_, i) => k.testBit i).map (·.1)
def edges (l : List (String × String)) : Slice xEdge := sl (l.map fun (a, b) => { «from» := g a, to := g b })
/-- The nodes that reach a node of `to` along the edges (`to` included). -/
def ancestors (l : List (String × String)) (to : List String) : List String :=
  (List.range 3).foldl (fun s _ => s ++ (l.filter fun (a, b) => s.contains b && !s.contains a).map (·.1)) to
def cyclic (l : List (String × String)) : Bool :=
  ["a", "b", "c"].any fun x => l.any fun (p, c) => c == x && (ancestors l [p]).contains x

#eval check "findCycle" <| graphs.flatMap fun l => [["a", "b", "c"], ["c", "b", "a"]].map fun ns =>
  let r := (ok? (xCycle (sl (ns.map g)) (edges l))).map strs
  (s!"edges {l}, nodes {ns}: {r}", match r with
    | none => false
    | some [] => !cyclic l
    | some c => cyclic l && c.length ≥ 2 && c.head? == c.getLast? && (c.zip c.tail).all l.contains)

#eval check "Subgraph" <| graphs.flatMap fun l => [[], ["a"], ["b"], ["a", "c"]].map fun ts =>
  let r := (ok? (xSubgraph (sl [g "a", g "b", g "c"]) (edges l) (sl (ts.map g)))).map fun m => ["a", "b", "c"].filter fun x => (m.get? (g x)).getD false
  eq s!"edges {l}, tasks {ts}" r (["a", "b", "c"].filter (ancestors l ts).contains)

/-! ## Probes -/

/-- The callbacks that a list of probe results gives. -/
def probeRun (s f : Int32) (rs : List Bool) : Option (List String) :=
  let rec go (a b : Int64) (rs : List Bool) (acc : List String) : Option (List String) := match rs with
    | [] => some acc
    | r :: rs => match ok? (xProbe { TCPSocket := some { Port := 1 }, SuccessThreshold := s, FailureThreshold := f } a b (e? (!r))) with
      | none => none
      | some (a, b, t) => go a b rs (acc ++ [String.join (join (strs t))])
  go 0 0 rs []

def probeWant (s f : Nat) (rs : List Bool) : List String :=
  (List.range rs.length).map fun i =>
    let p := (rs.take (i + 1)).reverse
    let run := (p.takeWhile (· == p.head!)).length
    if p.head! then (if run == s then "callback:ok" else "") else (if run == f then "callback:bad" else "")

def seqs : Nat → List (List Bool)
  | 0 => [[]]
  | n + 1 => (seqs n).flatMap fun l => [true :: l, false :: l]

#eval check "probe thresholds" <|
  ([(1, 1), (1, 2), (2, 1), (2, 3), (3, 2)].flatMap fun (s, f) => (seqs 6).map fun rs =>
    eq s!"successThreshold {s}, failureThreshold {f}, results {rs}" (probeRun (.ofNat s) (.ofNat f) rs) (probeWant s f rs)) ++
  [eq "default thresholds, 21 failures and a success" (probeRun 0 0 (List.replicate 21 false ++ [true])) (probeWant 1 20 (List.replicate 21 false ++ [true]))]

/-! ## Task nodes, title and color -/

#eval check "markStalled and unstall" <| phases.flatMap fun p =>
  let n : N := { name := "me", phase := p, gen := 3 }
  let live := p == "starting" || p == "running"
  match ok? (TaskNode.markStalled n.node 30000000000) with
  | some (m, ok, some n1) => match ok? (TaskNode.unstall (some n1)) with
    | some (ph, ok2, some n2) =>
      [(s!"{p}: markStalled gives {str m}, {ok}, phase {str n1.Phase}", ok == live && str n1.Phase == (if live then "stalled" else p) && (!live || n1.Message == m)),
       (s!"{p}: unstall after markStalled gives {str ph}, {ok2}, phase {str n2.Phase}", ok2 == (live || p == "stalled") && (p == "stalled" || str n2.Phase == p) && (!ok2 || n2.Phase == ph))]
    | _ => [(s!"{p}: unstall panics", false)]
  | _ => [(s!"{p}: markStalled panics", false)]

#eval check "setStatus, nextGen and the getters" <|
  let n : N := { name := "me", phase := "running", gen := 3 }
  match ok? (TaskNode.setStatus n.node (g "failed") (g "m")), ok? (TaskNode.nextGen n.node) with
  | some n1, some n2 =>
    [eq "setStatus, getPhase" ((ok? (TaskNode.getPhase n1)).map str) "failed", eq "setStatus, getMessage" ((ok? (TaskNode.getMessage n1)).map str) "m",
     eq "setStatus, getGen" (ok? (TaskNode.getGen n1)) 3, eq "nextGen, getGen" (ok? (TaskNode.getGen n2)) 4, eq "nextGen, getPhase" ((ok? (TaskNode.getPhase n2)).map str) "running"]
  | _, _ => [("a panic", false)]

#eval check "blocked" <| phases.flatMap fun p => kinds.map fun (t, k) =>
  let n : N := { name := "me", phase := p, type := t, ports := k }
  eq s!"phase {p}, type {t}, ports {k}" (ok? (TaskNode.blocked n.node)) (!n.up)

#eval check "terminal title" <|
  let j (n p : String) : N := { name := n, phase := p }
  let s (n p : String) : N := { name := n, phase := p, type := "Service" }
  ([([], "kit w"), ([j "a" "failed"], "kit w: failed (a)"), ([j "a" "failed", s "b" "failed"], "kit w: failed (2)"),
    ([j "a" "succeeded", s "b" "failed"], "kit w: failed (b)"),
    ([j "a" "succeeded"], "kit w: done"), ([j "a" "succeeded", j "b" "skipped"], "kit w: done"),
    ([j "a" "succeeded", s "b" "running"], "kit w: ready"), ([s "b" "stalled"], "kit w: ready"),
    ([j "a" "running", s "b" "running"], "kit w: starting (1/2)"), ([j "a" "pending", j "b" "skipped", s "c" "starting"], "kit w: starting (1/3)"),
    ([j "a" "stalled"], "kit w: starting (0/1)")] : List (List N × String)).map fun (l, w) =>
    eq s!"{l.map fun n => (n.name, n.phase, n.type)}" ((ok? (xTitle (g "w") (nodes l))).map str) w

#eval check "color code" <| ["", "a", "build", "zzzzzzzzzzzzzz", "é", "日本語"].map fun x =>
  let c := ok? (code (g x))
  (s!"{x}: {c}", match c with | some c => 0 ≤ c && c ≤ 255 | none => false)

/-! ## Types: concrete texts -/

def portOf (x : String) : Option (Bool × Nat × Nat) := match ok? (Port.Unstring (some {}) (g x)) with
  | some (e, some p) => some (if e.isNone then (true, p.ContainerPort.toNat, p.HostPort.toNat) else (false, 0, 0))
  | _ => none
#eval check "Port.Unstring" <|
  ([("80", true, 80, 80), ("80:90", true, 80, 90), ("8080:80", true, 8080, 80), ("65535", true, 65535, 65535), ("0:1", true, 0, 1), ("65536", false, 0, 0), ("80:65536", false, 0, 0), ("", false, 0, 0),
    ("a", false, 0, 0), ("80:", false, 0, 0), (":80", false, 0, 0), ("80:a", false, 0, 0), ("a:80", false, 0, 0), ("1:2:3", false, 0, 0), ("-1", false, 0, 0)] : List (String × Bool × Nat × Nat)).map
    fun (x, w) => eq s!"{x}" (portOf x) w
#eval check "Port.String and GetHostPort" <|
  ([(80, 0, "80", 80), (80, 80, "80", 80), (80, 90, "80:90", 90), (0, 0, "0", 0), (1, 65535, "1:65535", 65535)] : List (UInt16 × UInt16 × String × Nat)).flatMap fun (c, h, s, n) =>
    [eq s!"{c}, {h}" ((ok? (Port.String { ContainerPort := c, HostPort := h })).map str) s, eq s!"{c}, {h}" ((ok? (Port.GetHostPort { ContainerPort := c, HostPort := h })).map (·.toNat)) n]
#eval check "EnvVar" <|
  ([("A=b", some ("A", "b")), ("A=", some ("A", "")), ("A=b=c", some ("A", "b=c")), ("=b", some ("", "b")), ("A", none), ("", none), ("NAME= x y ", some ("NAME", " x y "))] : List (String × Option (String × String))).flatMap fun (x, w) =>
    let r := match ok? (EnvVar.Unstring (some {}) (g x)) with
      | some (none, some v) => some (some (str v.Name, str v.Value))
      | some (some _, _) => some none
      | _ => none
    let back := match r with
      | some (some (a, b)) => (ok? (EnvVar.String { Name := g a, Value := g b })).map fun (s, _) => str s
      | _ => some x
    [eq s!"Unstring {x}" (r.map toString) (toString w), eq s!"String after Unstring {x}" back x]
#eval check "HTTPGetAction" <|
  ([("", 0, "", "http://localhost:80"), ("", 8080, "/x", "http://localhost:8080/x"), ("HTTPS", 0, "/", "https://localhost:443/"), ("https", 8443, "/a", "https://localhost:8443/a"),
    ("http", 0, "/a", "http://localhost:80/a")] : List (String × UInt16 × String × String)).map fun (s, p, a, w) =>
    eq s!"GetURL {s} {p} {a}" ((ok? (HTTPGetAction.GetURL { Scheme := g s, Port := p, Path := g a })).map str) w
#eval check "HTTPGetAction.URL and TCPSocketAction.URL" <|
  let u (x : GoM (Option URL)) : Option String := match ok? x with | some (some u) => some s!"{str u.Scheme}|{str u.Host}|{str u.Path}" | _ => none
  [eq "http" (u (HTTPGetAction.URL { Port := 80, Path := g "/p" })) "http|localhost:80|/p",
   eq "HTTPS" (u (HTTPGetAction.URL { Scheme := g "HTTPS", Port := 443 })) "https|localhost:443|",
   eq "tcp" (u (TCPSocketAction.URL { Port := 5432 })) "tcp|localhost:5432|"]
#eval check "HTTPGetAction.Unstring" <|
  ([("http://localhost:8080/p", some ("http", 8080, "/p")), ("https://localhost/", some ("https", 0, "/")), ("http://:80", some ("http", 80, ""))] : List (String × Option (String × Nat × String))).map fun (x, w) =>
    let r := match ok? (HTTPGetAction.Unstring (some {}) (g x)) with
      | some (none, some a) => some (some (str a.Scheme, a.Port.toNat, str a.Path))
      | some (some _, _) => some none
      | _ => none
    eq x (r.map toString) (toString w)
#eval check "parsePort" <| ([("80", 80), ("", 0), ("65535", 65535), ("1", 1)] : List (String × Nat)).map fun (x, w) => eq x ((ok? (parsePort (g x))).map (·.toNat)) w
#eval check "Task.GetCommand" <|
  let c (t : Task) := (ok? (Task.GetCommand (some t))).map strs
  [eq "command" (c { Command := sl [g "a", g "b"] }) ["a", "b"], eq "sh" (c { Sh := g "echo 1" }) ["sh", "-c", "echo 1"], eq "none" (c {}) []]
#eval check "Task.Validate" <|
  bools.flatMap fun c => bools.flatMap fun s => bools.flatMap fun i => bools.map fun m =>
    let v (b : Bool) : Strings := sl (if b then [g "x"] else [])
    eq s!"command {c}, sh {s}, image {i}, manifests {m}: error"
      ((ok? (Task.Validate (some { Command := v c, Manifests := v m, Sh := if s then g "x" else default, Image := if i then g "x" else default }))).map (·.isSome))
      ((c && s) || (m && (c || s || i)))
#eval check "Task type, restart policy and probe" <|
  kinds.flatMap fun (t, k) => policies.flatMap fun r => bools.flatMap fun live => bools.flatMap fun ready =>
    let p : Option Probe := some { PeriodSeconds := 7 }
    let n : N := { name := "", phase := "", type := t, ports := k, policy := r }
    let task := { n.task with LivenessProbe := if live then p else none, ReadinessProbe := if ready then p else none }
    let svc := n.isService || (t == "" && (live || ready))
    let d := s!"type {t}, ports {k}, policy {r}, liveness {live}, readiness {ready}"
    let show_ (p : Option Probe) : String := match p with
      | none => "none" | some p => s!"{p.PeriodSeconds} {p.TCPSocket.map (·.Port.toNat)}"
    [eq (d ++ ": type") ((ok? (Task.GetType (some task))).map str) (if svc then "Service" else "Job"),
     eq (d ++ ": policy") ((ok? (Task.GetRestartPolicy (some task))).map str) (if r != "" then r else if svc then "Always" else "Never"),
     eq (d ++ ": readiness probe") ((ok? (Task.GetReadinessProbe (some task))).map show_) (if ready then "7 none" else if k > 0 then "0 (some 80)" else "none"),
     eq (d ++ ": liveness probe") ((ok? (Task.GetLivenessProbe (some task))).map show_) (if live then "7 none" else "none")]
#eval check "durations and thresholds" <|
  let d (x : GoM Duration) := (ok? x).map (·.toInt)
  let i (x : GoM Int64) := (ok? x).map (·.toInt)
  [eq "period default" (d (Probe.GetPeriod {})) 5000000000, eq "period 2" (d (Probe.GetPeriod { PeriodSeconds := 2 })) 2000000000,
   eq "delay default" (d (Probe.GetInitialDelay {})) 5000000000, eq "delay is the period" (d (Probe.GetInitialDelay { PeriodSeconds := 2 })) 2000000000,
   eq "delay 3" (d (Probe.GetInitialDelay { PeriodSeconds := 2, InitialDelaySeconds := 3 })) 3000000000,
   eq "failure threshold default" (i (Probe.GetFailureThreshold {})) 20, eq "failure threshold 4" (i (Probe.GetFailureThreshold { FailureThreshold := 4, SuccessThreshold := 6 })) 4,
   eq "success threshold default" (i (Probe.GetSuccessThreshold {})) 1, eq "success threshold 6" (i (Probe.GetSuccessThreshold { FailureThreshold := 4, SuccessThreshold := 6 })) 6,
   eq "grace period default" (d (Spec.GetTerminationGracePeriod (some {}))) 3000000000,
   eq "grace period 0" (d (Spec.GetTerminationGracePeriod (some { TerminationGracePeriodSeconds := some 0 }))) 0,
   eq "grace period 9" (d (Spec.GetTerminationGracePeriod (some { TerminationGracePeriodSeconds := some 9 }))) 9000000000,
   eq "stalled timeout default" (d (Task.GetStalledTimeout (some {}))) 30000000000,
   eq "stalled timeout 5" (d (Task.GetStalledTimeout (some { StalledTimeout := some { Duration := 5 } }))) 5]
#eval check "host ports" <|
  [eq "80, 81:82" ((ok? (Task.GetHostPorts (some { Ports := sl [{ ContainerPort := 80 }, { ContainerPort := 81, HostPort := 82 }] }))).map fun s => s.data.toList.map (·.toNat)) [80, 82]]
#eval check "lifecycle and mutex" <|
  let l : Option Lifecycle := some { OnSuccess := g "S", OnFailure := g "F" }
  let s (x : GoM GoString) := (ok? x).map str
  [eq "OnSuccess" (s (Lifecycle.GetOnSuccess l)) "S", eq "OnFailure" (s (Lifecycle.GetOnFailure l)) "F",
   eq "nil OnSuccess" (s (Lifecycle.GetOnSuccess none)) "", eq "nil OnFailure" (s (Lifecycle.GetOnFailure none)) "",
   eq "task OnSuccess" (s (Task.GetOnSuccess (some { Lifecycle := l }))) "S", eq "task OnFailure" (s (Task.GetOnFailure (some { Lifecycle := l }))) "F",
   eq "task without lifecycle" (s (Task.GetOnFailure (some {}))) "", eq "HasMutex nil" (ok? (Task.HasMutex none)) false,
   eq "HasMutex" (ok? (Task.HasMutex (some { Mutex := g "m" }))) true, eq "HasMutex, no mutex" (ok? (Task.HasMutex (some {}))) false]
#eval check "environment: the task wins over the workflow, env over envfile" <|
  let l (x : GoM (Slice GoString × Option Err)) := (ok? x).map fun (l, e) => (strs l, e.isSome)
  [eq "Environ" (l types.xEnviron) (["spec", "task"], false), eq "Task.Environ" (l types.xTaskEnviron) (["file", "env"], false),
   eq "Spec.Environ" (l types.xSpecEnviron) (["file", "env"], false)]
#eval check "lines of an env file" <|
  [eq "lines" ((ok? (types.xEnvLines (sl (["A=1", "", "  ", "# c", "  #d", " B=2 ", "C=#3"].map g)))).map strs) ["A=1", "B=2", "C=#3"]]

/-- In each method each read is after a lock and each write after a full lock, and the lock is given back. -/
def lockCase (name : String) (ev : List String) : String × Bool :=
  let step := fun ((good, held, dfr) : Bool × String × Bool) e => match e with
    | "Lock" | "RLock" => (good && held == "", e, dfr)
    | "Unlock" => (good && held == "Lock", "", dfr)
    | "RUnlock" => (good && held == "RLock", "", dfr)
    | "defer" => (good && held != "", held, true)
    | "read" => (good && held != "", held, dfr)
    | _ => (good && held == "Lock", held, dfr)
  let (good, held, dfr) := ev.foldl step (true, "", false)
  (s!"{name}: {ev}", good && (dfr == (held != "")))
partial def lockCases : List String → List (String × Bool)
  | "method" :: m :: t => lockCase m (t.takeWhile (· != "method")) :: lockCases (t.dropWhile (· != "method"))
  | _ => []
#eval check "the locks of TaskNode and logWriter" <| lockCases (((ok? internal.xLocks).map strs).getD [])
#eval check "ports order" <|
  let p : Ports := sl [{ ContainerPort := 9, HostPort := 1 }, { ContainerPort := 1, HostPort := 2 }]
  [eq "1 < 2" (ok? (Ports.Less p 0 1)) true, eq "2 < 1" (ok? (Ports.Less p 1 0)) false, eq "1 < 1" (ok? (Ports.Less p 0 0)) false]

end internal.checks
