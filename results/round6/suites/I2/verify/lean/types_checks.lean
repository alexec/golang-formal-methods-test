/- Texts and lists of internal/types on finite sets of inputs. -/
import Check
import internal.types.types_gen
open Go2Lean Check
namespace internal.types

def io {α} (x : GoIO α) : Option α := (val (x.run default)).map (·.1)
def nums : List Nat := [0, 1, 80, 443, 8080, 65535]

run_cmd all "Port: the text is container:host, or one number if they are equal" (nums.flatMap fun c => nums.map fun h => (c, h)) fun (c, h) =>
    (val (Port.String { ContainerPort := UInt16.ofNat c, HostPort := UInt16.ofNat h })).map str ==
      some (if h == 0 || h == c then s!"{c}" else s!"{c}:{h}")
run_cmd all "Port: Unstring reads what String gives" (nums.flatMap fun c => nums.map fun h => (c, h)) fun (c, h) =>
  let p : Port := { ContainerPort := UInt16.ofNat c, HostPort := UInt16.ofNat h }
  match val (Port.String p) with
  | some s => match val (Port.Unstring (some default) s) with
    | some (none, some q) => q.ContainerPort == p.ContainerPort && val (Port.GetHostPort q) == val (Port.GetHostPort p)
    | _ => false
  | none => false
run_cmd all "Port: a wrong text is an error" ["", "a", "a:80", "80:a", "1:2:3", "70000", "80:70000", ":", ":80", "80:", "-1"] fun s =>
  match val (Port.Unstring (some default) (gs s)) with
  | some (some _, _) => true
  | _ => false
run_cmd all "Ports: the map gives the host port of each container port" [[(80, 8080)], [(80, 0), (81, 9)], []] fun l =>
  match val (Ports.Map (sl (l.map fun ((c, h) : Nat × Nat) => { ContainerPort := UInt16.ofNat c, HostPort := UInt16.ofNat h }))) with
  | some m => l.all (fun (c, h) => m.find (UInt16.ofNat c) == UInt16.ofNat (if h == 0 then c else h)) && m.len.toInt == l.length
  | none => false

def texts := ["", "a", "a=b", "=", "x y"]
run_cmd all "EnvVar: the text is name=value, and Unstring reads it" (["A", "B_1", ""].flatMap fun n => texts.map fun v => (n, v)) fun (n, v) =>
  match val (EnvVar.String { Name := gs n, Value := gs v }) with
  | some (s, none) => str s == n ++ "=" ++ v && (match val (EnvVar.Unstring (some default) s) with
    | some (none, some e) => str e.Name == n && str e.Value == v
    | _ => false)
  | _ => false
run_cmd all "Strings: joined with a space" [[], ["a"], ["a", "b"], ["a", "", "c"]] fun l =>
  (val (Strings.String (sl (l.map gs)))).map str == some (" ".intercalate l)

def envs : List (List (String × String)) := [[], [("A", "1")], [("A", "2")], [("B", "x=y")]]
def em (l : List (String × String)) : EnvVars := mp (l.map fun (k, v) => (gs k, gs v))
run_cmd all "Environ: the variables of the spec and then of the task, so that the task wins" (envs.flatMap fun a => envs.map fun b => (a, b)) fun (a, b) =>
    match io (Environ { (default : Spec) with Env := em a } { (default : Task) with Env := em b }) with
    | some (l, none) => strs l == (a ++ b).map fun (k, v) => k ++ "=" ++ v
    | _ => false

def gets : List (String × Nat × String) :=
  ["", "http", "HTTP", "https", "HTTPS"].flatMap fun s => [0, 80, 8443].flatMap fun p => ["", "/", "/healthz"].map fun q => (s, p, q)
run_cmd all "HTTPGetAction: the URL that the probe reads" gets fun (s, p, q) =>
  let proto := if s == "" then "http" else s.toLower
  let port := if p > 0 then p else if proto == "https" then 443 else 80
  (val (HTTPGetAction.GetURL { Scheme := gs s, Port := UInt16.ofNat p, Path := gs q })).map str ==
    some s!"{proto}://localhost:{port}{q}"
run_cmd all "HTTPGetAction: Unstring reads scheme, port and path" [("http://localhost:80/x", "http", 80, "/x"), ("https://localhost/", "https", 0, "/"), ("http://localhost:8080", "http", 8080, "")] fun (u, s, p, q) =>
  match val (HTTPGetAction.Unstring (some default) (gs u)) with
  | some (none, some a) => str a.Scheme == s && a.Port.toNat == p && str a.Path == q
  | _ => false
run_cmd all "Probe: Unstring reads the action and the thresholds" [("tcp://localhost:80", true, "", 80, "", 0, 0), ("http://localhost:8080/h?successThreshold=2&failureThreshold=3", false, "http", 8080, "/h", 2, 3),
   ("tcp://localhost:9?failureThreshold=4", true, "", 9, "", 0, 4), ("https://localhost/ready?successThreshold=5", false, "https", 0, "/ready", 5, 0)] fun (u, tcp, s, port, path, st, ft) =>
  match val (Probe.Unstring (some default) (gs u)) with
  | some (none, some p) => p.SuccessThreshold.toInt == st && p.FailureThreshold.toInt == ft &&
    (if tcp then (p.TCPSocket.map (·.Port.toNat)) == some port && p.HTTPGet.isNone
     else p.TCPSocket.isNone && (p.HTTPGet.map fun a => (str a.Scheme, a.Port.toNat, str a.Path)) == some (s, port, path))
  | _ => false

end internal.types
