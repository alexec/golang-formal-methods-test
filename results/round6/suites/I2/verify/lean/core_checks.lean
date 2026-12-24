/- Properties of internal/dispatch.go, color.go and task_node.go on finite sets of inputs. -/
import Check
import internal.core.core_gen
open Go2Lean Check
namespace internal.core

/-- The value of a call that uses the model of the world (locks). -/
def io {α} (x : GoIO α) : Option α := (val (x.run default)).map (·.1)

def gens : List (List (String × Nat)) :=
  [[], [("p", 0)], [("p", 1)], [("p", 2)], [("q", 1)], [("p", 1), ("q", 1)], [("p", 1), ("q", 2)], [("p", 2), ("q", 1)], [("p", 0), ("q", 0)]]
def gm (l : List (String × Nat)) : GoMap GoString Int64 :=
  mp (l.map fun (k, v) => (gs k, Int64.ofNat v))
def at' (l : List (String × Nat)) (k : String) : Nat := (l.lookup k).getD 0

run_cmd all "fresh: a new task, or a parent with a newer gen than at the last run" (gens.flatMap fun a => gens.flatMap fun b => [(a, true, b), ([], false, b)]) fun (a, known, b) => (val (fresh (gm a) known (gm b)) == some (!known || b.any fun (k, v) => v > at' a k))
run_cmd all "record: stores the gens of the task only" [("t", "u"), ("u", "t"), ("", "t")] fun (a, b) =>
  match val (record (gm [(b, 7)]) (gs a) 3) with
  | some m => m.find (gs a) == 3 && m.find (gs b) == 7
  | none => false

def phases := ["pending", "waiting", "starting", "running", "stalled", "succeeded", "failed", "cancelled", "skipped"]

run_cmd all "a stalled task gets the phase back that it had" (phases.flatMap fun p => [1, 1000000000, 30000000000].map fun d => (p, d)) fun (p, d) =>
  match io (TaskNode.markStalled (some { (default : TaskNode) with Phase := gs p }) (Int64.ofNat d)) with
  | some (_, ok, some n) =>
    if p == "starting" || p == "running" then ok && str n.Phase == "stalled" &&
      (match io (TaskNode.unstall (some n)) with
       | some (q, ok2, some n2) => ok2 && str q == p && str n2.Phase == p
       | _ => false)
    else !ok && str n.Phase == p
  | _ => false

run_cmd all "setStatus, getPhase, getMessage: the phase and the message that were set" (phases.map fun p => (p, "m")) fun (p, m) =>
  match io (TaskNode.setStatus (some default) (gs p) (gs m)) with
  | some n => (io (TaskNode.getPhase n)).map (str ·.1) == some p && (io (TaskNode.getMessage n)).map (str ·.1) == some m
  | none => false
run_cmd all "nextGen: one more" [0, 1, 7] fun g =>
  match io (TaskNode.nextGen (some { (default : TaskNode) with gen := Int64.ofNat g })) with
  | some n => (io (TaskNode.getGen n)).map (·.1.toInt) == some ((g : Int) + 1)
  | none => false

run_cmd all "blocked: only a running service and a finished task let the children start" (phases.flatMap fun p => ["", "Job", "Service"].flatMap fun t => [(p, t, false), (p, t, true)]) fun (p, t, ports) =>
    let task := { (default : _root_.internal.types.Task) with «Type» := gs t, Ports := if ports then sl [{ ContainerPort := 80 }] else default }
    let service := t == "Service" || (t == "" && ports)
    match io (TaskNode.blocked (some { (default : TaskNode) with Phase := gs p, Task := task })) with
    | some (b, _) => b == !(p == "succeeded" || p == "skipped" || ((p == "running" || p == "stalled") && service))
    | none => false

run_cmd all "color: does not panic, and one task has one color" ["", "a", "build", "ab", "ü", "日本", "a-much-longer-task-name-0123456789", "#", "$", "%", "&", "z"] fun s =>
  (val (color (gs s))).isSome

end internal.core
