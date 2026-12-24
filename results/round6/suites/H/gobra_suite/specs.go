package main

import (
	"go/ast"
	"go/token"
	"strings"
)

const prelude = `package gen

type MetaDuration struct { Duration int }
type RWMutex struct { w bool; r int }

// ---- trusted stubs of the standard library
ensures r != nil
decreases
func mkErr() (r error)
func nondet() (r bool)
func nondetErr() (r error)
func anyStr() (r string)
ghost
decreases
pure func tail(s string) (r string)
ensures tail(r) == last
func sprintfLast(last string) (r string)
ensures r == (tail(s) == suffix)
func hasSuffix(s string, suffix string) (r bool)
ghost
decreases
pure func lowerG(s string) (r string)
ensures r == lowerG(s)
ensures s == "http" || s == "https" ==> r == s
func toLower(s string) (r string)
ghost
decreases
pure func joinG(a string, b string) (r string)
ensures r == joinG(a, b)
func joinPath(a string, b string) (r string)

// iterates over a map in any order
requires m != nil ==> acc(m, 1/8)
ensures  m != nil ==> acc(m, 1/8)
ensures  ok ==> m != nil && k elem domain(m) && !(k elem seen)
ensures  !ok && m != nil ==> domain(m) subset seen
func pickStr(m map[string]int, ghost seen set[string]) (k string, ok bool)

// file system: a fixed state
ghost
decreases
pure func existsG(p string) (r bool)
ghost
decreases
ensures 0 < r && r < nowG()
pure func mtimeG(p string) (r int)
ghost
decreases
ensures r > 0
pure func nowG() (r int)
ensures (r == nil) == existsG(p)
func statErr(p string) (r error)
ensures r == mtimeG(p)
func mtime(p string) (r int)
ensures r == nowG()
func nowT() (r int)

// ---- world of one task run
type Ctx struct { done bool }
type Sema struct { held int; key string }
type Cfg struct {
	Name, Mutex, Semaphore, Log, typ, policy, onSuccess, onFailure, child1, child2 string
	skip, inSkip, live, ready, hasPorts, childIn bool
}
type World struct {
	phase string
	nodeMu, mutexHeld, fileOpen, pillDue, runErr, hookLate bool
	mutexKey, hook, runPhase string
	wg, nStatus, nReset, nSent, gen, genAtRun, q1, q2, runs, hookCalls, restarts, restartWaits, live, ready int
}

requires acc(cx)
ensures  acc(cx) && (old(cx.done) ==> cx.done) && (r != nil) == cx.done
func ctxErr(cx *Ctx) (r error)
requires acc(cx) && acc(sm)
ensures  acc(cx) && acc(sm) && (old(cx.done) ==> cx.done)
ensures  r == nil ==> sm.held == old(sm.held) + n && sm.key == key
ensures  r != nil ==> sm.held == old(sm.held) && sm.key == old(sm.key) && cx.done
func semaAcquire(cx *Ctx, sm *Sema, key string, n int) (r error)
requires acc(cx)
ensures  acc(cx) && (old(cx.done) ==> cx.done)
func procRun(cx *Ctx) (r error)
`

type unit struct {
	name string
	dir  string // package directory
	fn   string
	sp   *spec
}

const service = `(#t.Type != "" ? #t.Type : ((len(#t.Ports) > 0 || #t.LivenessProbe != nil || #t.ReadinessProbe != nil) ? "Service" : "Job"))`

func svc(t string) string { return strings.ReplaceAll(service, "#t", t) }

const nn = "requires $r != nil ==> acc($r, 1/2)\nensures $r != nil ==> acc($r, 1/2)\n"
const ac = "requires acc($r, 1/2)\nensures acc($r, 1/2)\n"

func types_(n, c string, unroll int) unit {
	return unit{n, "internal/types", n, &spec{contract: c, unroll: unroll}}
}

// Port loops need read access to the elements
const portsAcc = "forall i int :: {&#p[i]} 0 <= i && i < len(#p) ==> acc(&#p[i], 1/4)"

func pa(p string) string { return strings.ReplaceAll(portsAcc, "#p", p) }

func skipRule(e ast.Expr) ast.Expr {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 1 && len(c.Args) != 0 {
		return e
	}
	if s, ok := c.Fun.(*ast.SelectorExpr); ok {
		switch s.Sel.Name {
		case "After":
			return &ast.ParenExpr{X: &ast.BinaryExpr{X: s.X, Op: token.GTR, Y: c.Args[0]}}
		case "Before":
			return &ast.ParenExpr{X: &ast.BinaryExpr{X: s.X, Op: token.LSS, Y: c.Args[0]}}
		case "ModTime":
			return &ast.CallExpr{Fun: X("mtime"), Args: []ast.Expr{&ast.ParenExpr{X: s.X}}}
		}
	}
	return e
}

func skipStmt(s ast.Stmt) ([]ast.Stmt, bool) {
	// stat, err := os.Stat(p)  ->  stat := p; err := statErr(stat)
	a, ok := s.(*ast.AssignStmt)
	if !ok || len(a.Rhs) != 1 || len(a.Lhs) != 2 {
		return nil, false
	}
	c, ok := a.Rhs[0].(*ast.CallExpr)
	if !ok || show(c.Fun) != "os.Stat" && show(c.Fun) != "os.Lstat" {
		return nil, false
	}
	j, ok := c.Args[0].(*ast.CallExpr)
	if !ok || show(j.Fun) != "filepath.Join" || len(j.Args) != 2 {
		bad("os.Stat argument")
	}
	st, e := show(a.Lhs[0]), show(a.Lhs[1])
	src := ""
	if st == "_" {
		st = "stat_"
	}
	src += st + " := joinPath(" + show(j.Args[0]) + ", " + show(j.Args[1]) + ")\n"
	return SS(src + e + " := statErr(" + st + ")"), true
}

func procRule(e ast.Expr) ast.Expr {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		if c, ok := u.X.(*ast.CompositeLit); ok {
			return X(`"` + show(c.Type) + `"`)
		}
	}
	if s, ok := e.(*ast.SelectorExpr); ok && show(s) == "log.Logger" {
		return X("int")
	}
	return e
}

func nodeRule(e ast.Expr) ast.Expr {
	if _, ok := e.(*ast.FuncType); ok {
		return X("int")
	}
	return e
}

func units() []unit {
	us := []unit{
		{"Blocked", "internal/verified/phase", "Blocked", &spec{contract: `
ensures #1 == (($1 == "running" || $1 == "stalled") ? $2 : !($1 == "succeeded" || $1 == "skipped"))`}},
		{"ForTask", "internal/verified/hook", "ForTask", &spec{contract: `
ensures #1 == ($1 ? $3 : $2)`}},
		{"ForGraph", "internal/verified/hook", "ForGraph", &spec{contract: `
ensures #1 == ($1 ? $4 : ($2 ? $3 : ""))`}},
		{"IndexEq", "internal/verified/envvar", "IndexEq", &spec{unroll: 4, contract: `
requires len($1) <= 3
ensures -1 <= #1 && #1 < len($1)
ensures #1 >= 0 ==> $1[#1] == '='
ensures forall i int :: 0 <= i && i < len($1) && (#1 < 0 || i < #1) ==> $1[i] != '='`}},
		types_("Lifecycle.GetOnSuccess", "requires $r != nil ==> acc($r, 1/4)\nensures $r != nil ==> acc($r, 1/4)\n"+`ensures #1 == ($r == nil ? "" : $r.OnSuccess)`, 0),
		types_("Lifecycle.GetOnFailure", "requires $r != nil ==> acc($r, 1/4)\nensures $r != nil ==> acc($r, 1/4)\n"+`ensures #1 == ($r == nil ? "" : $r.OnFailure)`, 0),
		types_("Port.GetHostPort", `ensures #1 == ($r.HostPort == 0 ? $r.ContainerPort : $r.HostPort)`, 0),
		types_("HTTPGetAction.GetProto", `ensures #1 == ($r.Scheme == "" ? "http" : lowerG($r.Scheme))`, 0),
		types_("HTTPGetAction.GetPort", `requires $r.Port >= 0
ensures #1 == ($r.Port != 0 ? $r.Port : ($r.Scheme != "" && lowerG($r.Scheme) == "https" ? 443 : 80))`, 0),
		types_("Probe.GetInitialDelay", `ensures #1 == ($r.InitialDelaySeconds != 0 ? int($r.InitialDelaySeconds) * 1000000000 : ($r.PeriodSeconds == 0 ? 5000000000 : int($r.PeriodSeconds) * 1000000000))`, 0),
		types_("Probe.GetPeriod", `ensures #1 == ($r.PeriodSeconds == 0 ? 5000000000 : int($r.PeriodSeconds) * 1000000000)`, 0),
		types_("Probe.GetFailureThreshold", `ensures #1 == ($r.FailureThreshold == 0 ? 20 : int($r.FailureThreshold))`, 0),
		types_("Probe.GetSuccessThreshold", `ensures #1 == ($r.SuccessThreshold == 0 ? 1 : int($r.SuccessThreshold))`, 0),
		types_("Spec.GetTerminationGracePeriod", ac+`
requires $r.TerminationGracePeriodSeconds != nil ==> acc($r.TerminationGracePeriodSeconds, 1/4)
ensures $r.TerminationGracePeriodSeconds != nil ==> acc($r.TerminationGracePeriodSeconds, 1/4)
ensures #1 == ($r.TerminationGracePeriodSeconds == nil ? 3000000000 : int(*$r.TerminationGracePeriodSeconds) * 1000000000)`, 0),
		types_("Task.HasMutex", nn+`ensures #1 == ($r != nil && $r.Mutex != "")`, 0),
		types_("Task.Validate", ac+`
ensures (#1 != nil) == ((len($r.Command) > 0 && $r.Sh != "") || (len($r.Manifests) > 0 && (len($r.Command) > 0 || $r.Sh != "" || $r.Image != "")))`, 0),
		types_("Task.GetType", "requires acc($r, 1/4)\nensures acc($r, 1/4)\n"+`ensures #1 == `+svc("$r"), 0),
		types_("Task.GetRestartPolicy", ac+`
ensures #1 == ($r.RestartPolicy != "" ? $r.RestartPolicy : (`+svc("$r")+` == "Service" ? "Always" : "Never"))`, 0),
		types_("Task.GetStalledTimeout", ac+`
requires $r.StalledTimeout != nil ==> acc($r.StalledTimeout, 1/4)
ensures $r.StalledTimeout != nil ==> acc($r.StalledTimeout, 1/4)
ensures #1 == ($r.StalledTimeout == nil ? 30000000000 : $r.StalledTimeout.Duration)`, 0),
		types_("Task.GetOnSuccess", ac+`
requires $r.Lifecycle != nil ==> acc($r.Lifecycle, 1/4)
ensures $r.Lifecycle != nil ==> acc($r.Lifecycle, 1/4)
ensures #1 == ($r.Lifecycle == nil ? "" : $r.Lifecycle.OnSuccess)`, 0),
		types_("Task.GetOnFailure", ac+`
requires $r.Lifecycle != nil ==> acc($r.Lifecycle, 1/4)
ensures $r.Lifecycle != nil ==> acc($r.Lifecycle, 1/4)
ensures #1 == ($r.Lifecycle == nil ? "" : $r.Lifecycle.OnFailure)`, 0),
		types_("Task.GetCommand", "requires acc($r, 1/4)\nensures acc($r, 1/4)\n"+`
ensures len($r.Command) > 0 ==> len(#1) == len($r.Command) && (forall i int :: {&#1[i]} 0 <= i && i < len(#1) ==> &#1[i] == &$r.Command[i])
ensures len($r.Command) == 0 && $r.Sh == "" ==> len(#1) == 0
ensures len($r.Command) == 0 && $r.Sh != "" ==> len(#1) == 3 && acc(&#1[0]) && acc(&#1[1]) && acc(&#1[2]) && #1[0] == "sh" && #1[1] == "-c" && #1[2] == $r.Sh`, 0),
		types_("Task.GetLivenessProbe", nn+`ensures $r == nil ==> #1 == nil
ensures $r != nil ==> #1 == $r.LivenessProbe`, 0),
		types_("Task.GetReadinessProbe", nn+`
requires $r != nil && len($r.Ports) > 0 ==> acc(&$r.Ports[0], 1/4)
ensures $r != nil && len($r.Ports) > 0 ==> acc(&$r.Ports[0], 1/4)
ensures $r == nil ==> #1 == nil
ensures $r != nil && $r.ReadinessProbe != nil ==> #1 == $r.ReadinessProbe
ensures $r != nil && $r.ReadinessProbe == nil && len($r.Ports) == 0 ==> #1 == nil
ensures $r != nil && $r.ReadinessProbe == nil && len($r.Ports) > 0 ==> #1 != nil && acc(#1) && #1.HTTPGet == nil && #1.TCPSocket != nil && acc(#1.TCPSocket) && #1.TCPSocket.Port == ($r.Ports[0].HostPort == 0 ? $r.Ports[0].ContainerPort : $r.Ports[0].HostPort) && #1.InitialDelaySeconds == 0 && #1.PeriodSeconds == 0 && #1.SuccessThreshold == 0 && #1.FailureThreshold == 0`, 0),
		types_("Task.GetHostPorts", ac+`
requires len($r.Ports) <= 2
requires `+pa("$r.Ports")+`
ensures `+pa("$r.Ports")+`
ensures len(#1) == len($r.Ports)
ensures forall i int :: {&#1[i]} 0 <= i && i < len(#1) ==> acc(&#1[i])
ensures forall i int :: {&#1[i]} 0 <= i && i < len(#1) ==> #1[i] == ($r.Ports[i].HostPort == 0 ? $r.Ports[i].ContainerPort : $r.Ports[i].HostPort)`, 2),
		types_("Ports.Len", `ensures #1 == len($r)`, 0),
		types_("Ports.Less", `
requires 0 <= $1 && $1 < len($r) && 0 <= $2 && $2 < len($r)
requires `+pa("$r")+`
ensures `+pa("$r")+`
ensures #1 == ($r[$1].HostPort < $r[$2].HostPort)`, 0),
		types_("Ports.Swap", `
requires 0 <= $1 && $1 < len($r) && 0 <= $2 && $2 < len($r) && $1 != $2
requires acc(&$r[$1]) && acc(&$r[$2])
ensures acc(&$r[$1]) && acc(&$r[$2])
ensures $r[$1] == old($r[$2]) && $r[$2] == old($r[$1])`, 0),
		types_("Ports.Map", `
requires len($r) <= 2
requires `+pa("$r")+`
ensures `+pa("$r")+`
ensures #1 != nil && acc(#1)
ensures forall k uint16 :: {k elem domain(#1)} k elem domain(#1) ==> (exists i int :: {&$r[i]} 0 <= i && i < len($r) && $r[i].ContainerPort == k)
ensures len($r) > 0 ==> $r[len($r)-1].ContainerPort elem domain(#1) && #1[$r[len($r)-1].ContainerPort] == ($r[len($r)-1].HostPort == 0 ? $r[len($r)-1].ContainerPort : $r[len($r)-1].HostPort)
ensures len($r) == 2 ==> $r[0].ContainerPort elem domain(#1)
ensures len($r) == 2 && $r[0].ContainerPort != $r[1].ContainerPort ==> #1[$r[0].ContainerPort] == ($r[0].HostPort == 0 ? $r[0].ContainerPort : $r[0].HostPort)`, 2),
		types_("EnvVar.Unstring", `
requires acc($r) && len($1) <= 3
ensures acc($r)
ensures #1 == nil ==> len($r.Name) < len($1) && $r.Name == $1[:len($r.Name)] && $r.Value == $1[len($r.Name)+1:] && $1[len($r.Name)] == '='
ensures #1 == nil ==> forall i int :: 0 <= i && i < len($r.Name) ==> $1[i] != '='
ensures #1 != nil ==> forall i int :: 0 <= i && i < len($1) ==> $1[i] != '='`, 0),
		{"Task.Skip", "internal/types", "Task.Skip", &spec{unroll: 2, exprRule: skipRule, stmtRule: skipStmt, contract: ac + `
requires len($r.Targets) <= 2 && len($r.Watch) <= 2
requires forall i int :: {&$r.Targets[i]} 0 <= i && i < len($r.Targets) ==> acc(&$r.Targets[i], 1/4)
requires forall i int :: {&$r.Watch[i]} 0 <= i && i < len($r.Watch) ==> acc(&$r.Watch[i], 1/4)
ensures forall i int :: {&$r.Targets[i]} 0 <= i && i < len($r.Targets) ==> acc(&$r.Targets[i], 1/4)
ensures forall i int :: {&$r.Watch[i]} 0 <= i && i < len($r.Watch) ==> acc(&$r.Watch[i], 1/4)
ensures len($r.Targets) == 0 ==> !#1
ensures #1 ==> forall i int :: {&$r.Targets[i]} 0 <= i && i < len($r.Targets) ==> existsG(joinG($r.WorkingDir, $r.Targets[i]))
ensures #1 ==> forall i, j int :: {&$r.Targets[i], &$r.Watch[j]} 0 <= i && i < len($r.Targets) && 0 <= j && j < len($r.Watch) && existsG(joinG($r.WorkingDir, $r.Watch[j])) ==> mtimeG(joinG($r.WorkingDir, $r.Targets[i])) > mtimeG(joinG($r.WorkingDir, $r.Watch[j]))
ensures len($r.Targets) == 1 && len($r.Watch) == 1 && existsG(joinG($r.WorkingDir, $r.Targets[0])) && (existsG(joinG($r.WorkingDir, $r.Watch[0])) ==> mtimeG(joinG($r.WorkingDir, $r.Targets[0])) > mtimeG(joinG($r.WorkingDir, $r.Watch[0]))) ==> #1
ensures len($r.Targets) > 0 && len($r.Watch) == 0 && (forall i int :: {&$r.Targets[i]} 0 <= i && i < len($r.Targets) ==> existsG(joinG($r.WorkingDir, $r.Targets[i]))) ==> #1`}},
		{"proc.New", "internal/proc", "New", &spec{exprRule: procRule, prep: func(d *ast.FuncDecl) {
			d.Type.Results.List[0].Type = X("string")
			d.Name = ast.NewIdent("procNew")
			d.Body.List = append(SS(G("share %s", paramNames(d.Type)[1])), d.Body.List...)
			for _, f := range d.Type.Params.List {
				if s, ok := f.Type.(*ast.StarExpr); ok && strings.HasPrefix(show(s), "*log.") {
					f.Type = X("int")
				}
			}
		}, contract: `
ensures #1 == ($2.Image != "" ? "container" : ((len($2.Command) > 0 || $2.Sh != "") ? "host" : (len($2.Manifests) > 0 ? "k8s" : "noop")))`}},
		// dispatch
		{"dispatches.fresh", "internal", "dispatches.fresh", &spec{unroll: 2, maps: "$2 *", contract: `
requires $r != nil ==> acc($r, 1/4)
requires $r != nil && $1 elem domain($r) && $r[$1] != nil ==> acc($r[$1], 1/4)
requires $2 != nil ==> acc($2, 1/4)
ensures $r != nil ==> acc($r, 1/4)
ensures $r != nil && $1 elem domain($r) && $r[$1] != nil ==> acc($r[$1], 1/4)
ensures $2 != nil ==> acc($2, 1/4)
ensures $r == nil || !($1 elem domain($r)) ==> #1
ensures $r != nil && $1 elem domain($r) && $r[$1] != nil && $2 != nil ==> #1 == (exists k string :: {k elem domain($2)} k elem domain($2) && $2[k] > $r[$1][k])`}},
		{"dispatches.record", "internal", "dispatches.record", &spec{contract: `
requires acc($r)
ensures acc($r)
requires $2 != nil && acc($2, 1/2)
ensures $1 elem domain($r) && $r[$1] != nil && acc($r[$1], 1/4) && acc($2, 1/4)
ensures domain($r[$1]) == domain($2)
ensures forall k string :: {k elem domain($2)} k elem domain($2) ==> $r[$1][k] == $2[k]
ensures forall k string :: {k elem domain($r)} k != $1 ==> (k elem domain($r)) == old(k elem domain($r))`}},
	}
	node := func(n, c string) {
		us = append(us, unit{"TaskNode." + n, "internal", "TaskNode." + n, &spec{guard: true, exprRule: nodeRule, contract: `
requires acc($r) && !$r.status.w && $r.status.r == 0
ensures acc($r) && !$r.status.w && $r.status.r == 0
` + c}})
	}
	same := func(fs ...string) string {
		r := ""
		for _, f := range fs {
			r += "ensures $r." + f + " == old($r." + f + ")\n"
		}
		return r
	}
	node("setStatus", same("gen", "cancel")+"ensures $r.Phase == $1 && $r.Message == $2")
	node("markStalled", same("gen", "cancel")+`
ensures #2 == (old($r.Phase) == "starting" || old($r.Phase) == "running")
ensures #2 ==> $r.Phase == "stalled" && #1 == $r.Message && tail($r.Message) == old($r.Phase)
ensures !#2 ==> $r.Phase == old($r.Phase) && $r.Message == old($r.Message)`)
	node("unstall", same("gen", "cancel")+`
ensures #2 == (old($r.Phase) == "stalled")
ensures #2 ==> $r.Phase == (tail(old($r.Message)) == "starting" ? "starting" : "running") && #1 == $r.Phase
ensures !#2 ==> $r.Phase == old($r.Phase) && $r.Message == old($r.Message)`)
	node("nextGen", same("Phase", "Message", "cancel")+"ensures $r.gen == old($r.gen) + 1")
	node("getGen", same("Phase", "Message", "cancel", "gen")+"ensures #1 == $r.gen")
	node("getPhase", same("Phase", "Message", "cancel", "gen", "Task.Type", "Task.LivenessProbe", "Task.ReadinessProbe")+"ensures len($r.Task.Ports) == old(len($r.Task.Ports))\nensures #1 == $r.Phase")
	node("getMessage", same("Phase", "Message", "cancel", "gen")+"ensures #1 == $r.Message")
	node("setCancel", same("Phase", "Message", "gen")+"ensures $r.cancel == $1")
	node("blocked", same("Phase", "Message", "gen", "cancel")+`
ensures #1 == (($r.Phase == "running" || $r.Phase == "stalled") ? `+svc("$r.Task")+` == "Job" : !($r.Phase == "succeeded" || $r.Phase == "skipped"))`)
	return us
}
