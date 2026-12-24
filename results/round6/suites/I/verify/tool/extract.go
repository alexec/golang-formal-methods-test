package main

// The engine (RunSubgraph and probeLoop) is one large function with
// goroutines, channels and closures, which go2lean cannot translate. extract
// makes small sequential functions (x...) from the CURRENT text of its parts:
//
//	xPoison    the poison pill case of the event loop (exit and ready decision)
//	xEvent     the task case of the event loop (blocked, fresh, cancel, start)
//	xShutdown  the end of the ctx.Done case (failures, graph hook, result)
//	xRun       the goroutine of one run of a task
//	xStatus, xQueue, xRestart, xReady, xLive   the closures of that goroutine
//	xProbe     one step of probeLoop after the probe gave its result
//	xFresh     dispatches.fresh, with d[task] as a parameter
//	xTitle     workflowTitle, with the nodes as a slice
//
// Control flow and conditions are the text of the source. A call with an
// effect becomes a line of a trace (tr = append(tr, "...")); an input from
// outside (an error of p.Run, a cancelled context) becomes a parameter. A
// statement that is not known here is left out; if later code needs its
// variables, the Go code does not compile and check.sh exits with 2.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
)

type rw struct {
	f    *file
	sub  func(e ast.Expr) (string, bool)        // replaces an expression
	stmt func(r *rw, s ast.Stmt) (string, bool) // replaces a statement
}

func (r *rw) src(n ast.Node) string {
	return string(r.f.src[r.f.fs.Position(n.Pos()).Offset:r.f.fs.Position(n.End()).Offset])
}

func (r *rw) expr(n ast.Node) string {
	var es []edit
	ast.Inspect(n, func(x ast.Node) bool {
		if e, ok := x.(ast.Expr); ok {
			if t, ok := r.sub(e); ok {
				es = append(es, edit{r.f.fs.Position(e.Pos()).Offset, r.f.fs.Position(e.End()).Offset, t})
				return false
			}
		}
		return true
	})
	return apply(r.src(n), r.f.fs.Position(n.Pos()).Offset, es)
}

func (r *rw) block(ss []ast.Stmt) string {
	var b strings.Builder
	for _, s := range ss {
		b.WriteString(r.one(s) + "\n")
	}
	return b.String()
}

func (r *rw) one(s ast.Stmt) string {
	if t, ok := r.stmt(r, s); ok {
		return t
	}
	switch s := s.(type) {
	case *ast.BlockStmt:
		return "{\n" + r.block(s.List) + "}"
	case *ast.IfStmt:
		t := "if "
		if s.Init != nil {
			if i := r.one(s.Init); i != "" {
				t += i + "; "
			}
		}
		t += r.expr(s.Cond) + " {\n" + r.block(s.Body.List) + "}"
		if s.Else != nil {
			t += " else " + r.one(s.Else)
		}
		return t
	case *ast.RangeStmt:
		t := "for "
		if s.Key != nil {
			t += r.src(s.Key)
			if s.Value != nil {
				t += ", " + r.src(s.Value)
			}
			t += " " + s.Tok.String() + " "
		}
		return t + "range " + r.expr(s.X) + " {\n" + r.block(s.Body.List) + "}"
	case *ast.SwitchStmt:
		t := "switch "
		if s.Init != nil {
			t += r.one(s.Init) + "; "
		}
		if s.Tag != nil {
			t += r.expr(s.Tag)
		}
		return t + " {\n" + r.block(s.Body.List) + "}"
	case *ast.CaseClause:
		if s.List == nil {
			return "default:\n" + r.block(s.Body)
		}
		var l []string
		for _, e := range s.List {
			l = append(l, r.expr(e))
		}
		return "case " + strings.Join(l, ", ") + ":\n" + r.block(s.Body)
	}
	return r.expr(s)
}

func call(n ast.Node) (*ast.CallExpr, string) {
	if s, ok := n.(*ast.ExprStmt); ok {
		n = s.X
	}
	c, ok := n.(*ast.CallExpr)
	if !ok {
		return nil, ""
	}
	return c, path(c.Fun)
}

func path(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if p := path(e.X); p != "" {
			return p + "." + e.Sel.Name
		}
		return "?." + e.Sel.Name
	}
	return ""
}

func tr(x string) string { return "tr = append(tr, " + x + ")" }

func hasLit(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			found = true
		}
		return !found
	})
	return found
}

// common replacements of expressions
func subst(r *rw) func(ast.Expr) (string, bool) {
	return func(e ast.Expr) (string, bool) {
		switch e := e.(type) {
		case *ast.SelectorExpr:
			switch path(e) {
			case "subgraph.Nodes", "dag.Nodes":
				return "nodes", true
			}
		case *ast.IndexExpr:
			switch path(e.X) {
			case "subgraph.Parents":
				return "parents", true
			case "subgraph.Children":
				return "children", true
			}
		case *ast.CallExpr:
			switch path(e.Fun) {
			case "t.Skip", "node.Task.Skip":
				return "skip", true
			case "errors.Is":
				if len(e.Args) == 2 && r.src(e.Args[0]) == "ctx.Err()" {
					return "cancelled", true
				}
			case "lastRuns.fresh":
				return "xFresh(seen, hasSeen, " + r.expr(e.Args[1]) + ")", true
			}
		case *ast.BinaryExpr:
			// go2lean has no nil slice that differs from an empty slice
			if p := path(e.X); strings.HasSuffix(p, ".Ports") && path(e.Y) == "nil" {
				if strings.HasPrefix(p, "t.") {
					p = "node.Task" + p[1:]
				}
				if e.Op == token.NEQ {
					return "len(" + p + ") > 0", true
				}
				return "len(" + p + ") == 0", true
			}
			if r.src(e.X) == "ctx.Err()" && path(e.Y) == "nil" {
				if e.Op == token.NEQ {
					return "cancelled", true
				}
				return "!cancelled", true
			}
		}
		return "", false
	}
}

// effects are the statements with an effect or an input from outside
func effects(r *rw, s ast.Stmt) (string, bool) {
	c, name := call(s)
	if c != nil {
		switch name {
		case "setNodeStatus", "node.setStatus":
			i := len(c.Args) - 2
			if i >= 0 {
				return tr(`"status"`) + "\n" + tr(r.expr(c.Args[i])), true
			}
		case "runLifecycleHook":
			return tr(`"hook"`) + "\n" + tr(r.expr(c.Args[0])), true
		case "queueChildren", "restart", "cancel", "node.nextGen", "node.doCancel", "node.setCancel", "sendStatus", "ringTerminalBell", "wg.Add", "wg.Wait", "wg.Done":
			return tr(`"` + name + `"`), true
		case "lastRuns.record":
			return tr(`"record"`), true
		case "node.mu.Lock", "mu.Lock":
			return tr(`"` + name + `"`), true
		case "callback":
			return tr(`"callback"`) + "\n" + "if " + r.expr(c.Args[0]) + " {\n" + tr(`"ok"`) + "\n} else {\n" + tr(`"bad"`) + "\n}", true
		}
		return "", true
	}
	switch s := s.(type) {
	case *ast.SendStmt:
		if path(s.Chan) == "events" {
			v := s.Value
			if c, n := call(v); c != nil && n == "childEvent" {
				return tr(`"child"`) + "\n" + tr(r.expr(c.Args[0])), true
			}
			if path(v) == "poisonPill" {
				return tr(`"pill"`), true
			}
			return tr(`"event"`) + "\n" + tr(r.expr(v)), true
		}
		return "", true
	case *ast.DeferStmt:
		if l, ok := s.Call.Fun.(*ast.FuncLit); ok {
			t := ""
			for i := len(l.Body.List) - 1; i >= 0; i-- {
				if c, n := call(l.Body.List[i]); c != nil {
					t += tr(`"defer `+n+`"`) + "\n"
				} else if x, ok := l.Body.List[i].(*ast.SendStmt); ok && path(x.Value) == "poisonPill" {
					t += tr(`"defer pill"`) + "\n"
				}
			}
			return t, true
		}
		return tr(`"defer ` + path(s.Call.Fun) + `"`), true
	case *ast.GoStmt:
		if _, ok := s.Call.Fun.(*ast.FuncLit); ok {
			return tr(`"start"`), true
		}
		return tr(`"go ` + path(s.Call.Fun) + `"`), true
	case *ast.DeclStmt:
		if hasLit(s) || strings.Contains(r.src(s), "logWriter") {
			return "", true
		}
	case *ast.AssignStmt:
		if hasLit(s) || len(s.Rhs) != 1 {
			return "", true
		}
		if c, name := call(s.Rhs[0]); c != nil {
			in := ""
			switch name {
			case "os.Create":
				in = "createErr"
			case "p.Run":
				in = "runErr"
			case "sema.Acquire":
				in = "acquireErr"
			case "node.Task.GetRestartPolicy", "t.GetRestartPolicy", "t.GetType", "node.Task.GetType", "node.getPhase", "t.GetReadinessProbe", "t.GetLivenessProbe", "hook.ForTask", "hook.ForGraph", "append", "getNode":
				return "", false
			}
			if in == "" {
				return "", true
			}
			for _, l := range s.Lhs {
				if path(l) == "err" {
					pre := ""
					if name == "p.Run" {
						pre = tr(`"RUN"`) + "\n"
					}
					return pre + "err " + s.Tok.String() + " " + in, true
				}
			}
			return "", true
		}
		switch path(s.Lhs[0]) {
		case "out":
			return "", true
		}
	}
	return "", false
}

const module0 = `import (
	"slices"
	"github.com/kitproj/kit/internal/types"
	"github.com/kitproj/kit/internal/verified/hook"
)
`

func extract() {
	p := load("internal")
	var out strings.Builder
	have := map[string]bool{}
	emit := func(name, s string) {
		if !have[name] {
			have[name] = true
			out.WriteString("\n" + s + "\n")
		}
	}
	mk := func(f *file) *rw {
		r := &rw{f: f, stmt: effects}
		r.sub = subst(r)
		return r
	}
	for _, f := range p.files {
		r := mk(f)
		ast.Inspect(f.af, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				switch recvName(n) + n.Name.Name {
				case "workflowTitle":
					emit("xTitle", "func xTitle(name string, nodes []*TaskNode) string {\n"+r.src(n.Body)[1:])
				case "DAG.findCycle":
					lift(r, n, "Cycle", emit)
				case "DAG.Subgraph":
					lift(r, n, "Subgraph", emit)
				case "dispatches.fresh":
					fresh(r, n, emit)
				case "probeLoop":
					probe(r, n, emit)
				}
			case *ast.CaseClause:
				if len(n.List) == 1 && len(n.Body) > 0 {
					if _, ok := n.List[0].(*ast.StructType); ok {
						emit("xPoison", poison(f, n))
					}
				}
				if len(n.List) >= 1 {
					for _, e := range n.List {
						if path(e) == "childEvent" {
							emit("xEvent", event(f, n))
							break
						}
					}
				}
			case *ast.CommClause:
				if n.Comm != nil && strings.Contains(r.src(n.Comm), "ctx.Done()") {
					for i, s := range n.Body {
						if strings.Contains(r.src(s), "wg.Wait()") && !hasLit(s) {
							emit("xShutdown", shutdown(f, n.Body[i+1:]))
						}
					}
				}
			case *ast.GoStmt:
				if l, ok := n.Call.Fun.(*ast.FuncLit); ok && strings.Contains(r.src(l), "p.Run(") {
					emit("xRun", "func xRun(node *TaskNode, tasksToSkip []string, skip, hasLive, hasReady, cancelled0, cancelled bool, acquireErr, createErr, runErr error) []string {\ntr := []string{}\n"+run(r, l.Body.List)+"return tr\n}")
				}
			case *ast.AssignStmt:
				if len(n.Rhs) == 1 && len(n.Lhs) == 1 {
					if l, ok := n.Rhs[0].(*ast.FuncLit); ok {
						closure(r, path(n.Lhs[0]), l, emit)
					}
				}
			case *ast.IfStmt:
				if n.Init != nil {
					for _, k := range []string{"Readiness", "Liveness"} {
						if strings.Contains(r.src(n.Init), "Get"+k+"Probe()") {
							ast.Inspect(n.Body, func(m ast.Node) bool {
								if l, ok := m.(*ast.FuncLit); ok && len(l.Type.Params.List) == 2 {
									emit("x"+k, "func x"+k+"("+r.src(l.Type.Params)[1:len(r.src(l.Type.Params))-1]+") []string {\ntr := []string{}\n"+returns(r).block(l.Body.List)+"return tr\n}")
								}
								return true
							})
						}
					}
				}
			}
			return true
		})
	}
	locks(p, emit)
	virtual(p, "package internal\n"+module0+out.String())

	// the package types
	t := load("internal/types")
	out.Reset()
	for _, f := range t.files {
		for _, d := range f.af.Decls {
			if d, ok := d.(*ast.FuncDecl); ok {
				switch recvName(d) + d.Name.Name {
				case "Environ":
					environ(mk(f), d, "xEnviron", emit)
				case "Task.Environ":
					environ(mk(f), d, "xTaskEnviron", emit)
				case "Spec.Environ":
					environ(mk(f), d, "xSpecEnviron", emit)
				case "readEnvfile":
					envfile(mk(f), d, emit)
				}
			}
		}
	}
	virtual(t, "package types\n"+out.String())
}

// virtual adds the extracted source to the package as one more file
func virtual(p *pkg, src string) {
	f := &file{src: []byte(src), fs: token.NewFileSet(), imports: map[string]string{"slices": "slices", "types": module + "internal/types", "hook": module + "internal/verified/hook", "log": "log", "maps": "maps", "fmt": "fmt", "strings": "strings"}}
	var err error
	if f.af, err = parser.ParseFile(f.fs, "extracted.go", src, 0); err != nil {
		die("the extracted code does not parse: %v\n%s", err, src)
	}
	for _, d := range f.af.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.TYPE {
			t := g.Specs[0].(*ast.TypeSpec)
			p.decls[t.Name.Name] = &decl{t.Name.Name, t, f, "type"}
			p.order = append(p.order, t.Name.Name)
		}
		if d, ok := d.(*ast.FuncDecl); ok {
			p.decls[d.Name.Name] = &decl{d.Name.Name, d, f, "func"}
			p.order = append(p.order, d.Name.Name)
		}
	}
	p.files = append(p.files, f)
}

// returns makes a rewriter in which a return gives the trace
func returns(r *rw) *rw {
	q := &rw{f: r.f}
	q.sub = subst(q)
	q.stmt = func(_ *rw, s ast.Stmt) (string, bool) {
		if _, ok := s.(*ast.ReturnStmt); ok {
			return "return tr", true
		}
		return effects(q, s)
	}
	return q
}

func run(r *rw, ss []ast.Stmt) string {
	q := returns(r)
	first := true
	base := q.sub
	q.sub = func(e ast.Expr) (string, bool) {
		if id, ok := e.(*ast.Ident); ok && id.Name == "t" {
			return "node.Task", true
		}
		t, ok := base(e)
		// the first question about ctx is before the run, the others after it
		if ok && first && t == "cancelled" {
			first = false
			return "cancelled0", true
		}
		return t, ok
	}
	inner := q.stmt
	q.stmt = func(x *rw, s ast.Stmt) (string, bool) {
		if i, ok := s.(*ast.IfStmt); ok && i.Init != nil {
			for k, v := range map[string]string{"GetReadinessProbe()": "hasReady", "GetLivenessProbe()": "hasLive"} {
				if b, ok := i.Cond.(*ast.BinaryExpr); ok && strings.Contains(r.src(i.Init), k) && path(b.Y) == "nil" {
					if b.Op == token.EQL {
						v = "!" + v
					}
					t := "if " + v + " {\n" + q.block(i.Body.List) + "}"
					if i.Else != nil {
						t += " else " + q.one(i.Else)
					}
					return t, true
				}
			}
		}
		if a, ok := s.(*ast.AssignStmt); ok && path(a.Lhs[0]) == "t" {
			return "", true
		}
		return inner(x, s)
	}
	return q.block(ss)
}

func closure(r *rw, name string, l *ast.FuncLit, emit func(string, string)) {
	body := func() string { return returns(r).block(l.Body.List) + "return tr\n}" }
	switch name {
	case "setNodeStatus":
		emit("xStatus", "func xStatus(phase string, message string) []string {\ntr := []string{}\n"+body())
	case "queueChildren":
		q := returns(r)
		inner := q.stmt
		q.stmt = func(x *rw, s ast.Stmt) (string, bool) {
			if a, ok := s.(*ast.AssignStmt); ok && strings.HasPrefix(r.src(a.Rhs[0]), "subgraph.Nodes[") {
				return "", false
			}
			return inner(x, s)
		}
		emit("xQueue", "func xQueue(children []string, nodes map[string]bool) []string {\ntr := []string{}\n"+q.block(l.Body.List)+"return tr\n}")
	case "restart":
		// the select: take the clause of the timer
		for _, s := range l.Body.List {
			if sel, ok := s.(*ast.SelectStmt); ok {
				for _, c := range sel.Body.List {
					c := c.(*ast.CommClause)
					k := "xRestart"
					if c.Comm != nil && strings.Contains(r.src(c.Comm), "ctx.Done()") {
						k = "xRestartCancelled"
					}
					emit(k, "func "+k+"(node *TaskNode) []string {\ntr := []string{}\n"+returns(r).block(c.Body)+"return tr\n}")
				}
				return
			}
		}
		emit("xRestart", "func xRestart(node *TaskNode) []string {\ntr := []string{}\n"+body())
	}
}

func poison(f *file, n *ast.CaseClause) string {
	r := &rw{f: f}
	r.sub = subst(r)
	r.stmt = func(_ *rw, s ast.Stmt) (string, bool) {
		if c, name := call(s); c != nil {
			switch name {
			case "cancel":
				return "stop = true", true
			case "delete":
				return "", false
			}
			return "", true
		}
		if f, ok := s.(*ast.RangeStmt); ok && !decides(f) {
			return "", true // a loop that only writes to the log
		}
		return "", false
	}
	return "func xPoison(taskNames []string, nodes []*TaskNode, allRunning bool, graphCompleted bool) (bool, bool, bool) {\nstop := false\n" + r.block(n.Body) + "return stop, allRunning, graphCompleted\n}"
}

// decides tells if the loop has an assignment, a delete or a cancel
func decides(n ast.Node) bool {
	d := false
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok == token.ASSIGN {
				d = true
			}
		case *ast.ReturnStmt, *ast.IncDecStmt:
			d = true
		case *ast.CallExpr:
			if p := path(n.Fun); p == "delete" || p == "cancel" || p == "runLifecycleHook" {
				d = true
			}
		}
		return !d
	})
	return d
}

func event(f *file, n *ast.CaseClause) string {
	r := &rw{f: f}
	base := subst(r)
	r.sub = func(e ast.Expr) (string, bool) {
		if ix, ok := e.(*ast.IndexExpr); ok && path(ix.X) == "subgraph.Nodes" {
			return "xNode(nodes, " + r.src(ix.Index) + ")", true
		}
		if id, ok := e.(*ast.Ident); ok && id.Name == "ok" {
			return "isChild", true
		}
		return base(e)
	}
	r.stmt = func(_ *rw, s ast.Stmt) (string, bool) {
		if b, ok := s.(*ast.BranchStmt); ok && b.Tok == token.CONTINUE {
			return "return tr", true
		}
		if a, ok := s.(*ast.AssignStmt); ok && len(a.Rhs) == 1 {
			t := r.src(a)
			if strings.Contains(t, ".(childEvent)") || strings.Contains(t, ".(string)") || hasLit(a) {
				return "", true
			}
			if c, name := call(a.Rhs[0]); c != nil && name == "context.WithCancel" {
				return "", true
			}
			if path(a.Lhs[0]) == "allRunning" {
				return tr(`"allRunning=false"`), true
			}
			if a.Tok == token.DEFINE && len(a.Lhs) == 1 && strings.HasPrefix(r.src(a.Rhs[0]), "subgraph.Nodes[") {
				return r.expr(a) + "\n_ = " + path(a.Lhs[0]), true
			}
			return "", false
		}
		if i, ok := s.(*ast.IfStmt); ok && i.Init != nil && strings.Contains(r.src(i), "taskName =") {
			return "", true // the name of the task is a parameter
		}
		if d, ok := s.(*ast.DeclStmt); ok && strings.Contains(r.src(d), "taskName") {
			return "", true
		}
		return effects(r, s)
	}
	return "func xNode(nodes []*TaskNode, name string) *TaskNode {\nfor _, n := range nodes {\nif n.Name == name {\nreturn n\n}\n}\nreturn nil\n}\n\n" +
		"func xEvent(taskName string, isChild bool, parents []string, nodes []*TaskNode, seen map[string]int, hasSeen bool) []string {\ntr := []string{}\n" + r.block(n.Body) + "return tr\n}"
}

func shutdown(f *file, ss []ast.Stmt) string {
	r := &rw{f: f}
	base := subst(r)
	r.sub = func(e ast.Expr) (string, bool) {
		if c, ok := e.(*ast.CallExpr); ok {
			switch path(c.Fun) {
			case "wf.Lifecycle.GetOnSuccess":
				return "onSuccess", true
			case "wf.Lifecycle.GetOnFailure":
				return "onFailure", true
			}
		}
		return base(e)
	}
	r.stmt = func(_ *rw, s ast.Stmt) (string, bool) {
		if t, ok := s.(*ast.ReturnStmt); ok {
			if len(t.Results) == 1 && path(t.Results[0]) == "nil" {
				return "return hookName, false", true
			}
			return "return hookName, true", true
		}
		if c, name := call(s); c != nil {
			if name == "runLifecycleHook" {
				return "hookName = " + r.expr(c.Args[0]), true
			}
			return "", true
		}
		// variables of the log line only
		if a, ok := s.(*ast.AssignStmt); ok {
			if v := path(a.Lhs[0]); v == "color" || v == "faint" {
				return "", true
			}
		}
		return "", false
	}
	return "func xShutdown(nodes []*TaskNode, graphCompleted bool, onSuccess, onFailure string) (string, bool) {\nhookName := \"\"\n" + r.block(ss) + "}"
}

func fresh(r *rw, n *ast.FuncDecl, emit func(string, string)) {
	recv := n.Recv.List[0].Names[0].Name
	ps := []string{}
	for _, f := range n.Type.Params.List {
		for _, id := range f.Names {
			ps = append(ps, id.Name)
		}
	}
	if len(ps) != 2 {
		return
	}
	names := []string{"seen0", "hasSeen"}
	q := &rw{f: r.f}
	q.sub = func(e ast.Expr) (string, bool) {
		if c, ok := e.(*ast.IndexExpr); ok && path(c.X) == recv && path(c.Index) == ps[0] {
			return names[0], true
		}
		return "", false
	}
	q.stmt = func(_ *rw, s ast.Stmt) (string, bool) {
		if a, ok := s.(*ast.AssignStmt); ok && len(a.Rhs) == 1 && len(a.Lhs) == 2 && r.src(a.Rhs[0]) == recv+"["+ps[0]+"]" {
			for i := range names {
				if x := path(a.Lhs[i]); x != "_" {
					names[i] = x
				}
			}
			return "", true
		}
		return "", false
	}
	body := q.block(n.Body.List)
	emit("xFresh", "func xFresh("+names[0]+" map[string]int, "+names[1]+" bool, "+ps[1]+" map[string]int) bool {\n"+body+"}")
}

func probe(r *rw, n *ast.FuncDecl, emit func(string, string)) {
	var loop *ast.ForStmt
	ast.Inspect(n.Body, func(n ast.Node) bool {
		if l, ok := n.(*ast.ForStmt); ok && loop == nil {
			loop = l
		}
		return loop == nil
	})
	if loop == nil {
		return
	}
	var ss []ast.Stmt
	ast.Inspect(loop.Body, func(n ast.Node) bool {
		var l []ast.Stmt
		switch n := n.(type) {
		case *ast.BlockStmt:
			l = n.List
		case *ast.CommClause:
			l = n.Body
		}
		for i, s := range l {
			t := r.src(s)
			if _, ok := s.(*ast.CommClause); ok {
				continue
			}
			if ss == nil && !strings.Contains(t, "ctx.Done()") && (strings.Contains(t, "successes") || strings.Contains(t, "failures")) {
				ss = l[i:]
			}
		}
		return ss == nil
	})
	q := returns(r)
	emit("xProbe", "func xProbe(probe types.Probe, successes, failures int, err error) (int, int, []string) {\ntr := []string{}\n"+strings.ReplaceAll(q.block(ss), "return tr", "return successes, failures, tr")+"return successes, failures, tr\n}")
}
