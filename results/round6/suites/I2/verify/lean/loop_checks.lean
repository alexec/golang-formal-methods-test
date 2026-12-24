/- Properties of the main loop and of the goroutine of a task (internal/run.go), and of probeLoop. -/
import Check
import internal.loop.loop_gen
open Go2Lean Check
namespace internal.loop

def bools := [false, true]
def types := ["Job", "Service"]
def policies := ["Always", "Never", "OnFailure"]

def tyOf (s : String) : _root_.internal.types.TaskType := gs s

/-- Each combination of what a run of a task reads from the world. -/
def runs : List In := Id.run do
  let mut l := []
  for c in bools do for cl in bools do for sk in bools do for mu in bools do for se in bools do
    for ae in bools do for li in bools do for re in bools do for po in bools do for lf in bools do
      for er in bools do for hl in bools do for ty in types do for rp in policies do
        l := { Cancelled := c, CancelledLater := cl, Skip := sk, Mutex := mu, Semaphore := se, AcquireErr := ae,
               Liveness := li, Readiness := re, Ports := po, LogFileErr := lf, RunErr := er, HasLog := hl,
               «Type» := tyOf ty, Restart := gs rp : In } :: l
  return l

/-- The trace with the deferred calls at its end. -/
def trace (r : GoM (Slice GoString × Slice GoString)) : List String :=
  match val r with
  | some (tr, df) => strs tr ++ (strs df).reverse
  | none => ["PANIC"]

def svc (i : In) := i.Type == tyOf "Service"
/-- The run gets to the start of the process. -/
def starts (i : In) := !i.Cancelled && !i.Skip && !(i.Semaphore && i.AcquireErr) && !i.LogFileErr
def acquires (i : In) := !i.Cancelled && !i.Skip && i.Semaphore

def onTask (name : String) (p : In → List String → Bool) := all name runs fun i => p i (trace (Task i))

run_cmd onTask "task: does not panic" fun _ t => !t.contains "PANIC"
run_cmd onTask "task: two runs of a task exclude each other" fun _ t =>
  t.count "node.mu.Lock" == 1 && t.count "node.mu.Unlock" == 1 &&
  (after t "node.mu.Unlock").all (fun s => !(s.startsWith "status:" || s == "run")) &&
  (upto t "node.mu.Lock").all (fun s => !(s.startsWith "status:" || s == "run"))
run_cmd onTask "task: wg.Done, the poison pill and cancel at each end" fun _ t =>
  t.count "wg.Done" == 1 && (after t "wg.Done").all (fun s => !(s.startsWith "status:" || s == "run" || s == "queueChildren")) &&
  t.contains "send:poisonPill" && t.contains "cancel"
run_cmd onTask "task: a run that was cancelled while it waited does nothing" fun i t =>
  !i.Cancelled || t.all fun s => !(s.startsWith "status:" || s == "run" || s == "queueChildren" || s == "restart" || s.startsWith "hook")
run_cmd onTask "task: the process starts one time if and only if it must" fun i t =>
  t.count "run" == (if starts i then 1 else 0)
run_cmd onTask "task: a skipped task ends as skipped and then lets its children start" fun i t =>
  !(i.Skip && !i.Cancelled) || ((statuses t).getLast? == some "skipped" && before t "status:skipped" "queueChildren" &&
    !t.contains "mu.Lock" && !t.contains "acquire" && !(t.any (·.startsWith "hook")) && !t.contains "restart")
run_cmd onTask "task: only a skipped task has the phase skipped" fun i t => (t.contains "status:skipped") == (i.Skip && !i.Cancelled)
run_cmd onTask "task: the mutex is held during the run and released one time" fun i t =>
  if i.Mutex && !i.Cancelled && !i.Skip then
    before t "mu.Lock" "mu.Unlock" && (!starts i || (before t "mu.Lock" "run" && before t "run" "mu.Unlock"))
  else !t.contains "mu.Lock" && !t.contains "mu.Unlock"
run_cmd onTask "task: the semaphore is held during the run and released one time" fun i t =>
  t.count "acquire" == (if acquires i then 1 else 0) &&
  t.count "sema.Release" == (if acquires i && !i.AcquireErr then 1 else 0) &&
  (!(acquires i && starts i) || (before t "acquire" "run" && before t "run" "sema.Release"))
-- Acquire fails only when the run is cancelled. Now the phase is then "failed"
-- (a defect, see REPORT.md), so "cancelled" is right too.
run_cmd onTask "task: ends if the semaphore or the log file fails" fun i t =>
  !(!i.Cancelled && !i.Skip && !starts i) || (statuses t).getLast? == some "failed" ||
    (acquires i && i.AcquireErr && (statuses t).getLast? == some "cancelled")
run_cmd onTask "task: the probes start if and only if they are set" fun i t =>
  let on := !i.Cancelled && !i.Skip && !(i.Semaphore && i.AcquireErr)
  t.count "go:probeLoop:liveFunc" == (if on && i.Liveness then 1 else 0) &&
  t.count "go:probeLoop:readyFunc" == (if on && i.Readiness then 1 else 0)
run_cmd onTask "task: the phase when the process starts" fun i t =>
  !starts i || (statuses (upto t "run")).getLast? == some (if svc i && i.Ports then "starting" else "running")
run_cmd onTask "task: before the process ends, only a service with no ports lets its children start" fun i t =>
  !starts i || (if svc i && !i.Ports then before (upto t "run") "status:running" "queueChildren"
    else !(upto t "run").contains "queueChildren")
run_cmd onTask "task: the phase when the process has ended" fun i t =>
  !starts i || statuses (after t "run") == [if i.CancelledLater then "cancelled" else if i.RunErr then "failed" else "succeeded"]
run_cmd onTask "task: the hook of the result runs one time, after the phase is set" fun i t =>
  let h := t.filter (·.startsWith "hook")
  if starts i && !i.CancelledLater then
    h == [if i.RunErr then "hook:failed" else "hook:succeeded"] &&
    before (after t "run") (if i.RunErr then "status:failed" else "status:succeeded") (h.headD "")
  else h == []
run_cmd onTask "task: restarts by the restart policy" fun i t =>
  t.count "restart" == (if starts i && !i.CancelledLater && (i.Restart == gs "Always" || (i.RunErr && i.Restart != gs "Never")) then 1 else 0)
run_cmd onTask "task: after the process, only success lets the children start" fun i t =>
  !starts i || (after t "run").count "queueChildren" == (if !i.CancelledLater && !i.RunErr then 1 else 0)
run_cmd onTask "task: success is set before the children start" fun i t =>
  !(starts i && !i.CancelledLater && !i.RunErr) || before (after t "run") "status:succeeded" "queueChildren"

run_cmd all "a failed liveness probe fails and stops the run" bools fun ok =>
  let t := trace (LiveFunc { OK := ok })
  if ok then t.all (fun s => !(s.startsWith "status:" || s == "cancel")) else t.contains "status:failed" && t.contains "cancel"
run_cmd all "a readiness probe: running and then the children, or failed and stop" bools fun ok =>
  let t := trace (ReadyFunc { OK := ok })
  if ok then statuses t == ["running"] && before t "status:running" "queueChildren" && !t.contains "cancel"
  else statuses t == ["failed"] && t.contains "cancel" && !t.contains "queueChildren"
run_cmd all "queueChildren: a new gen, and then a child event for the children in the subgraph" bools fun g =>
  let t := trace (QueueChildren { InGraph := g })
  if g then before t "node.nextGen" "send:childEvent(child)" && (t.filter (·.startsWith "send:")).length == 1
  else t.contains "node.nextGen" && !(t.any (·.startsWith "send:"))
run_cmd all "restart: sends the task again unless the run is cancelled" bools fun c =>
  let t := trace (Restart { Cancelled := c })
  t.count "send:node.Name" == (if c then 0 else 1)
run_cmd one "setNodeStatus: sets the phase before it wakes the main loop" <| before (trace (SetNodeStatus {})) "node.setStatus" "send:poisonPill"

def events : List (In × List Bool × Bool) := Id.run do
  let mut l := []
  for c in bools do for f in bools do for a in bools do
    for b in [[], [false], [true], [false, true], [true, false], [false, false], [true, true]] do
      l := ({ Child := c, Fresh := f : In }, b, a) :: l
  return l

run_cmd all "event: a task runs if no parent blocks it and the event is new" events fun (i, b, a) =>
  match val (Event i (sl b) a) with
  | none => false
  | some (tr, r) =>
    let t := strs tr
    if b.contains true || (i.Child && !i.Fresh) then t == [] && r == a
    else t.count "lastRuns.record" == 1 && before t "node.doCancel" "node.setCancel" &&
      before t "node.setCancel" "go" && before t "wg.Add" "go" && r == false

def phases := ["pending", "waiting", "starting", "running", "stalled", "succeeded", "failed", "cancelled", "skipped"]
def nodeKinds (n : String) : List Node := Id.run do
  let mut l := []
  for p in phases do for t in types do for r in policies do
    l := { Name := gs n, Phase := gs p, «Type» := tyOf t, Restart := gs r } :: l
  return l

def pills : List (List String × List Node × Bool) := Id.run do
  let mut l := []
  for a in nodeKinds "a" do
    for ar in bools do l := (["a"], [a], ar) :: l
    for b in nodeKinds "b" do
      l := (["a", "b"], [a, b], false) :: (["b"], [a, b], true) :: l
  return l

def is (n : Node) (l : List String) := l.contains (str n.Phase)
def complete (n : Node) := is n ["succeeded", "skipped"] || (is n ["running", "stalled"] && n.Type == tyOf "Service")

def onPill (name : String) (p : List Node → List Node → Bool → List String → Bool → Bool → Bool) :=
  all name pills fun (q, ns, a) =>
    match val (Poison (sl (q.map gs)) (sl ns) a false) with
    | none => false
    | some (tr, run, done) => p (ns.filter fun n => q.contains (str n.Name)) ns a (strs tr) run done

def allDone (req : List Node) := req.all fun n => complete n && n.Restart != gs "Always"
def failFast (ns : List Node) := ns.any fun n => is n ["failed"] && n.Restart == gs "Never"

run_cmd onPill "end: completed if and only if each requested task is complete and none restarts" fun q _ _ _ _ d => d == allDone q
run_cmd onPill "end: kit stops if and only if all is complete or a task failed for good" fun q ns _ t _ _ =>
  t.contains "cancel" == (allDone q || failFast ns)
run_cmd onPill "end: all requested tasks are running" fun q _ _ _ r _ => allDone q || r == q.all complete

def probes : List (Bool × Nat × Nat × Nat × Nat) := Id.run do
  let mut l := []
  for ok in bools do for s in [0, 1, 2, 3, 7] do for f in [0, 1, 2, 3, 7] do for st in [1, 2, 3] do for ft in [1, 2, 3, 20] do
    if s == 0 || f == 0 then l := (ok, s, f, st, ft) :: l
  return l

run_cmd all "probe: consecutive results count, and a threshold calls back one time" probes fun (ok, s, f, st, ft) =>
  match val (Probe ok (Int64.ofNat s) (Int64.ofNat f) (Int64.ofNat st) (Int64.ofNat ft)) with
  | none => false
  | some (tr, s', f') =>
    let t := (strs tr).filter (·.startsWith "callback")
    if ok then s'.toInt == s + 1 && f'.toInt == 0 && t == (if s + 1 == st then ["callback:true"] else [])
    else s'.toInt == 0 && f'.toInt == f + 1 && t == (if f + 1 == ft then ["callback:false"] else [])

end internal.loop
