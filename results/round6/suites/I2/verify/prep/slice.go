package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The slicer turns a piece of a function that go2lean cannot read (contexts,
// goroutines, processes) into a function that it can read. It keeps the control
// flow and the data of the current source. A call, a send, a go and a defer
// become an entry of a trace, and a condition on the world (did the process
// fail? is the context cancelled?) becomes a field of the input In. A
// statement or a condition that it does not know stays as it is; go2lean then
// rejects it and the suite ends with status 2.

type slicer struct {
	fset  *token.FileSet
	exprs map[string]string // source of an expression -> its replacement
	calls map[string]string // function in an assignment -> statement that replaces it
	quiet *regexp.Regexp    // calls that are only output
	b     strings.Builder
}

func (s *slicer) src(n any) string {
	var b bytes.Buffer
	if err := printer.Fprint(&b, s.fset, n); err != nil {
		die("%v", err)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// src2 is src with its lines.
func (s *slicer) src2(n any) string {
	var b bytes.Buffer
	if err := printer.Fprint(&b, s.fset, n); err != nil {
		die("%v", err)
	}
	return b.String()
}

func (s *slicer) x(e ast.Expr) string {
	if e == nil {
		return ""
	}
	t := s.src(e)
	if r, ok := s.exprs[t]; ok {
		return r
	}
	switch e := e.(type) {
	case *ast.ParenExpr:
		return "(" + s.x(e.X) + ")"
	case *ast.UnaryExpr:
		return e.Op.String() + s.x(e.X)
	case *ast.BinaryExpr:
		// the operands of an equality can be in either order
		if r, ok := s.exprs[s.src(e.Y)+" "+e.Op.String()+" "+s.src(e.X)]; ok {
			return r
		}
		return s.x(e.X) + " " + e.Op.String() + " " + s.x(e.Y)
	case *ast.CallExpr:
		var a []string
		for _, y := range e.Args {
			a = append(a, s.x(y))
		}
		return s.x(e.Fun) + "(" + strings.Join(a, ", ") + ")"
	case *ast.IndexExpr:
		return s.x(e.X) + "[" + s.x(e.Index) + "]"
	case *ast.SelectorExpr:
		return s.x(e.X) + "." + e.Sel.Name
	}
	return t
}

func (s *slicer) emit(list, label string) {
	fmt.Fprintf(&s.b, "%s = append(%s, %q)\n", list, list, label)
}

// act writes the trace entries of a call.
func (s *slicer) act(list, prefix string, c *ast.CallExpr) {
	if fl, ok := c.Fun.(*ast.FuncLit); ok {
		if prefix == "go:" {
			s.emit(list, "go")
			return
		}
		for _, st := range fl.Body.List {
			switch st := st.(type) {
			case *ast.SendStmt:
				s.emit(list, prefix+"send:"+s.src(st.Value))
			case *ast.ExprStmt:
				if c, ok := st.X.(*ast.CallExpr); ok {
					s.act(list, prefix, c)
				}
			default:
				die("a deferred function that the slicer does not know: %s", s.src(st))
			}
		}
		return
	}
	f := s.src(c.Fun)
	if s.quiet.MatchString(f) {
		return
	}
	switch f {
	case "setNodeStatus", "node.setStatus":
		if bl, ok := c.Args[len(c.Args)-2].(*ast.BasicLit); ok {
			f = "status:" + strings.Trim(bl.Value, `"`)
		}
	case "runLifecycleHook":
		h, ok := c.Args[0].(*ast.CallExpr)
		if !ok || s.src(h.Fun) != "hook.ForTask" || len(h.Args) != 3 {
			die("a call of a hook that the slicer does not know: %s", s.src(c))
		}
		if s.src(h.Args[1]) != "t.GetOnSuccess()" || s.src(h.Args[2]) != "t.GetOnFailure()" {
			s.emit(list, "hook:wrong names")
			return
		}
		fmt.Fprintf(&s.b, "if %s {\n", s.x(h.Args[0]))
		s.emit(list, "hook:failed")
		s.b.WriteString("} else {\n")
		s.emit(list, "hook:succeeded")
		s.b.WriteString("}\n")
		return
	case "callback":
		f += ":" + s.src(c.Args[0])
	case "probeLoop":
		f += ":" + s.src(c.Args[2])
	}
	s.emit(list, prefix+f)
}

func (s *slicer) block(l []ast.Stmt) {
	for _, st := range l {
		s.stmt(st)
	}
}

func (s *slicer) assign(a *ast.AssignStmt) {
	if len(a.Rhs) == 1 {
		switch r := a.Rhs[0].(type) {
		case *ast.FuncLit:
			return // a fragment of its own
		case *ast.CallExpr:
			f := s.src(r.Fun)
			if t, ok := s.calls[f]; ok {
				s.b.WriteString(t + "\n")
				return
			}
		}
		if t, ok := s.calls[s.src(a)]; ok {
			s.b.WriteString(t + "\n")
			return
		}
	}
	var l, r []string
	for _, e := range a.Lhs {
		l = append(l, s.x(e))
	}
	for _, e := range a.Rhs {
		r = append(r, s.x(e))
	}
	fmt.Fprintf(&s.b, "%s %s %s\n", strings.Join(l, ", "), a.Tok, strings.Join(r, ", "))
}

func (s *slicer) stmt(st ast.Stmt) {
	switch st := st.(type) {
	case nil, *ast.EmptyStmt:
	case *ast.ExprStmt:
		c, ok := st.X.(*ast.CallExpr)
		if !ok {
			die("unknown statement: %s", s.src(st))
		}
		if s.src(c.Fun) == "delete" {
			s.b.WriteString(s.x(c) + "\n")
			return
		}
		s.act("tr", "", c)
	case *ast.SendStmt:
		s.emit("tr", "send:"+s.src(st.Value))
	case *ast.DeferStmt:
		s.act("df", "", st.Call)
	case *ast.GoStmt:
		s.act("tr", "go:", st.Call)
	case *ast.AssignStmt:
		s.assign(st)
	case *ast.BlockStmt:
		s.b.WriteString("{\n")
		s.block(st.List)
		s.b.WriteString("}\n")
	case *ast.IfStmt:
		if st.Init != nil {
			if r, ok := s.exprs[s.src(st.Init)+"; "+s.src(st.Cond)]; ok {
				fmt.Fprintf(&s.b, "if %s {\n", r)
			} else {
				s.stmt(st.Init)
				fmt.Fprintf(&s.b, "if %s {\n", s.x(st.Cond))
			}
		} else {
			fmt.Fprintf(&s.b, "if %s {\n", s.x(st.Cond))
		}
		s.block(st.Body.List)
		if st.Else != nil {
			s.b.WriteString("} else {\n")
			s.stmt(st.Else)
		}
		s.b.WriteString("}\n")
	case *ast.RangeStmt:
		tmp := s.b.String()
		s.b.Reset()
		s.block(st.Body.List)
		body := s.b.String()
		s.b.Reset()
		s.b.WriteString(tmp)
		if !regexp.MustCompile(`=|delete|return|\+\+`).MatchString(body) {
			return // only output
		}
		k, v, use := "_", "", ""
		if st.Key != nil {
			k = s.src(st.Key)
		}
		if st.Value != nil {
			v = ", " + s.src(st.Value)
			if s.src(st.Value) != "_" {
				use = "_ = " + s.src(st.Value) + "\n"
			}
		}
		fmt.Fprintf(&s.b, "for %s%s := range %s {\n%s%s}\n", k, v, s.x(st.X), use, body)
	case *ast.SwitchStmt:
		fmt.Fprintf(&s.b, "switch %s {\n", s.x(st.Tag))
		for _, c := range st.Body.List {
			c := c.(*ast.CaseClause)
			var l []string
			for _, e := range c.List {
				l = append(l, s.x(e))
			}
			if l == nil {
				s.b.WriteString("default:\n")
			} else {
				fmt.Fprintf(&s.b, "case %s:\n", strings.Join(l, ", "))
			}
			s.block(c.Body)
		}
		s.b.WriteString("}\n")
	case *ast.SelectStmt:
		// "the context is cancelled" or the other case
		for i, c := range st.Body.List {
			c := c.(*ast.CommClause)
			cond := "!in.Cancelled"
			if c.Comm != nil && strings.Contains(s.src(c.Comm), "ctx.Done()") {
				cond = "in.Cancelled"
			} else if len(st.Body.List) != 2 {
				die("unknown select: case %d", i)
			}
			fmt.Fprintf(&s.b, "if %s {\n", cond)
			s.block(c.Body)
			s.b.WriteString("}\n")
		}
	case *ast.BranchStmt:
		if r, ok := s.calls[st.Tok.String()]; ok {
			s.b.WriteString(r + "\n")
			return
		}
		s.b.WriteString(s.src(st) + "\n")
	case *ast.ReturnStmt:
		if r, ok := s.calls["return"]; ok {
			s.b.WriteString(r + "\n")
			return
		}
		s.b.WriteString(s.src(st) + "\n")
	case *ast.IncDecStmt:
		s.b.WriteString(s.x(st.X) + st.Tok.String() + "\n")
	default:
		s.b.WriteString(s.src(st) + "\n")
	}
}

var quiet = regexp.MustCompile(`^(logger\.\w+|log\.\w+|setTerminalTitle|ringTerminalBell|file\.\w+|sendStatus|stallTimers\[node\.Name\]\.Reset)$`)

const sliceHead = `// Package loop has the pieces of internal/run.go and internal/probe.go that prep
// takes from the current source. Do not edit it.
package loop

import "github.com/kitproj/kit/internal/types"

// In is what the pieces read from the world.
type In struct {
	Cancelled, CancelledLater, Skip, Mutex, Semaphore, AcquireErr, Liveness, Readiness, Ports, LogFileErr, RunErr, OK, InGraph, Child, Fresh, HasLog bool
	Type    types.TaskType
	Restart string
}

// Node is a node of the graph as the main loop sees it.
type Node struct {
	Name, Phase, Restart string
	Type                 types.TaskType
	Ports                bool
}
`

func sliceRun(root, out string) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(root, "internal/run.go"), nil, 0)
	if err != nil {
		die("%v", err)
	}
	pf, err := parser.ParseFile(fset, filepath.Join(root, "internal/probe.go"), nil, 0)
	if err != nil {
		die("%v", err)
	}
	lits := map[string]*ast.FuncLit{}
	var poison, event *ast.CaseClause
	var task *ast.FuncLit
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == 1 && len(n.Rhs) == 1 {
				if id, ok := n.Lhs[0].(*ast.Ident); ok {
					if fl, ok := n.Rhs[0].(*ast.FuncLit); ok {
						lits[id.Name] = fl
					}
				}
			}
		case *ast.CaseClause:
			for _, e := range n.List {
				if _, ok := e.(*ast.StructType); ok {
					poison = n
				}
				if id, ok := e.(*ast.Ident); ok && id.Name == "childEvent" {
					event = n
				}
			}
		}
		return true
	})
	if poison == nil || event == nil {
		die("run.go: the cases of the main loop are not there any more")
	}
	for _, st := range event.Body {
		if g, ok := st.(*ast.GoStmt); ok {
			if fl, ok := g.Call.Fun.(*ast.FuncLit); ok {
				task = fl
			}
		}
	}
	if task == nil {
		die("run.go: the goroutine of a task is not there any more")
	}
	var o strings.Builder
	o.WriteString(sliceHead)

	exprs := map[string]string{
		"ctx.Err() != nil":                          "in.Cancelled",
		"ctx.Err() == nil":                          "!in.Cancelled",
		"errors.Is(ctx.Err(), context.Canceled)":    "in.CancelledLater",
		"t.Skip()":                                  "in.Skip",
		"slices.Contains(tasksToSkip, node.Name)":   "false",
		`t.Mutex != ""`:                             "in.Mutex",
		"t.HasMutex()":                              "in.Mutex",
		`t.Semaphore != ""`:                         "in.Semaphore",
		`t.Log != ""`:                               "in.HasLog",
		"probe := t.GetLivenessProbe(); probe != nil":  "in.Liveness",
		"probe := t.GetReadinessProbe(); probe != nil": "in.Readiness",
		"t.GetType()":                               "in.Type",
		"t.Ports != nil":                            "in.Ports",
		"len(t.Ports) > 0":                          "in.Ports",
		"t.GetRestartPolicy()":                      "in.Restart",
		"err != nil":                                "err",
		"err == nil":                                "!err",
		"live":                                      "in.OK",
		"ready":                                     "in.OK",
		"_, ok := subgraph.Nodes[child]; ok":        "in.InGraph",
		"subgraph.Children[node.Name]":              "[]string{\"child\"}",
	}
	calls := map[string]string{
		"return":         "return tr, df",
		"os.Create":      "err = in.LogFileErr",
		"sema.Acquire":   "tr = append(tr, \"acquire\")\nerr = in.AcquireErr",
		"p.Run":          "tr = append(tr, \"run\")\nerr = in.RunErr",
		"util.GetMutex":  "",
		"semaphores.Get": "",
		"proc.New":       "",
		"log.New":        "",
		"funcWriter":     "",
		"io.MultiWriter": "",
		"t := node.Task": "",
		"out = buf":      "",
	}
	frag := func(name, params string, body []ast.Stmt) {
		s := &slicer{fset: fset, exprs: exprs, calls: calls, quiet: quiet}
		s.block(body)
		fmt.Fprintf(&o, "\n//lean:ensures true\nfunc %s(%s) (tr []string, df []string) {\nerr := false\n_ = err\n%sreturn tr, df\n}\n", name, params, s.b.String())
	}
	var body []ast.Stmt
	for _, st := range task.Body.List {
		if d, ok := st.(*ast.DeclStmt); ok { // var out io.Writer = ...
			_ = d
			continue
		}
		body = append(body, st)
	}
	frag("Task", "in In", body)
	for _, n := range []string{"liveFunc", "readyFunc", "queueChildren", "restart", "setNodeStatus"} {
		if lits[n] == nil {
			die("run.go: the function literal %s is not there any more", n)
		}
		calls2 := lits[n].Body.List
		frag(strings.ToUpper(n[:1])+n[1:], "in In", calls2)
	}

	// what the main loop does for the event of a task, up to the go statement
	s := &slicer{fset: fset, quiet: quiet, exprs: map[string]string{
		"parent.blocked()": "parentBlocked",
		"subgraph.Parents[taskName]":                              "blocked",
		"_, ok := x.(childEvent); ok && !lastRuns.fresh(taskName, parentGens)": "in.Child && !in.Fresh",
	}, calls: map[string]string{
		"continue":             "return tr, allRunning",
		"context.WithCancel":   "",
		"parent := subgraph.Nodes[parentName]": "",
		"node := subgraph.Nodes[taskName]": "",
		"parentGens := map[string]int{}": "",
	}}
	for _, st := range event.Body {
		if d, ok := st.(*ast.DeclStmt); ok && s.src(d) == "var taskName string" {
			continue
		}
		if i, ok := st.(*ast.IfStmt); ok && i.Init != nil && s.src(i.Init) == "name, ok := x.(childEvent)" {
			continue
		}
		if r, ok := st.(*ast.RangeStmt); ok && s.src(r.X) == "subgraph.Parents[taskName]" {
			if strings.Contains(s.src(r.Body), "getGen()") {
				continue
			}
			r.Key, r.Value = ast.NewIdent("_"), ast.NewIdent("parentBlocked")
		}
		if g, ok := st.(*ast.GoStmt); ok {
			want := "node, runCtx, runCancel"
			var a []string
			for _, e := range g.Call.Args {
				a = append(a, s.src(e))
			}
			if strings.Join(a, ", ") != want {
				s.emit("tr", "go with "+strings.Join(a, ", "))
				continue
			}
		}
		s.stmt(st)
	}
	body2 := strings.ReplaceAll(s.b.String(), "blocked := false", "isBlocked := false")
	body2 = regexp.MustCompile(`(?m)\bblocked = true`).ReplaceAllString(body2, "isBlocked = true")
	body2 = regexp.MustCompile(`(?m)^if (!?)blocked \{`).ReplaceAllString(body2, "if ${1}isBlocked {")
	fmt.Fprintf(&o, "\n//lean:ensures true\nfunc Event(in In, blocked []bool, allRunning bool) (tr []string, running bool) {\n%sreturn tr, allRunning\n}\n", body2)

	// the check for the end, which each poison pill starts
	s = &slicer{fset: fset, quiet: quiet, exprs: map[string]string{
		"subgraph.Nodes":               "nodes",
		"node.getPhase()":              "node.Phase",
		"node.Task.GetRestartPolicy()": "node.Restart",
		"node.Task.GetType()":          "node.Type",
		"node.Task.Ports != nil":       "node.Ports",
		"node.Task.Ports":              "[]int{}",
	}, calls: map[string]string{}}
	for _, st := range poison.Body {
		s.stmt(st)
	}
	fmt.Fprintf(&o, "\n//lean:ensures true\nfunc Poison(taskNames []string, nodes []Node, allRunning, graphCompleted bool) (tr []string, running, completed bool) {\n%sreturn tr, allRunning, graphCompleted\n}\n", s.b.String())

	// the thresholds of a probe: the statements after the probe itself
	s = &slicer{fset: fset, quiet: quiet, exprs: map[string]string{
		"err == nil": "ok", "err != nil": "!ok",
		"probe.GetSuccessThreshold()": "st",
		"probe.GetFailureThreshold()": "ft",
	}, calls: map[string]string{}}
	found := false
	ast.Inspect(pf, func(n ast.Node) bool {
		c, ok := n.(*ast.CommClause)
		if !ok || c.Comm != nil {
			return true
		}
		for i, st := range c.Body {
			if _, ok := st.(*ast.IfStmt); ok && i >= 1 && strings.Contains(s.src(st), "net.Dial") {
				found = true
				for _, st := range c.Body[i+1:] {
					if e, ok := st.(*ast.ExprStmt); ok {
						if c, ok := e.X.(*ast.CallExpr); ok && s.src(c.Fun) == "time.Sleep" {
							continue
						}
					}
					s.stmt(st)
				}
				return false
			}
		}
		return true
	})
	if !found {
		die("probe.go: the loop of probeLoop is not there any more")
	}
	txt := s.b.String()
	fmt.Fprintf(&o, "\n//lean:ensures true\nfunc Probe(ok bool, successes, failures, st, ft int) (tr []string, s int, f int) {\n%sreturn tr, successes, failures\n}\n", txt)

	dir := filepath.Join(out, "internal/loop")
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "loop.go"), []byte(o.String()), 0o644); err != nil {
		die("%v", err)
	}
}
