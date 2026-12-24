package main

import (
	"go/ast"
	"go/token"
	"strings"
)

const loopPrelude = `
type M struct {
	phase, hook string
	addR, addP, delR, delP, cancelled, graphCompleted, allRunning bool
	oldCancelled, newCtx, cancelSet, waited, due, slept bool
	pgens, recorded, wg, started, fails, hookCalls, consOK, consBad, outcomes int
}
type C struct {
	name, typ, policy, onSuccess, onFailure, node1, node2 string
	pendingEmpty, remainingEmpty, isChild, fresh bool
	st, ft int
}
ghost
decreases
pure func blockedG(name string) (r bool)
ensures r == blockedG(name)
func isBlocked(name string) (r bool)
ensures r == (empty ? 0 : 1)
func count(empty bool) (r int)
`

func onlyLogs(b ast.Stmt) bool {
	ok := true
	ast.Inspect(b, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SendStmt, *ast.IncDecStmt, *ast.GoStmt, *ast.DeferStmt, *ast.ReturnStmt, *ast.BranchStmt:
			ok = false
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				ok = false
			}
		case *ast.ExprStmt:
			if c, is := n.X.(*ast.CallExpr); !is || !strings.HasPrefix(show(c.Fun), "logger.") {
				ok = false
			}
		}
		return ok
	})
	return ok
}

func loopExpr(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.CallExpr:
		switch f := show(e.Fun); f {
		case "node.getPhase":
			return X("m.phase")
		case "node.getMessage", "parent.getMessage", "parent.getPhase":
			return X("anyStr()")
		case "node.Task.GetRestartPolicy":
			return X("c.policy")
		case "node.Task.GetType":
			return X("c.typ")
		case "parent.blocked":
			return X("isBlocked(parent)")
		case "len":
			switch show(e.Args[0]) {
			case "pendingTasks":
				return X("count(c.pendingEmpty)")
			case "remainingTasks":
				return X("count(c.remainingEmpty)")
			case "failures":
				return X("m.fails")
			}
		case "wf.Lifecycle.GetOnSuccess":
			return X("c.onSuccess")
		case "wf.Lifecycle.GetOnFailure":
			return X("c.onFailure")
		}
	case *ast.Ident:
		switch e.Name {
		case "graphCompleted", "allRunning":
			return X("m." + e.Name)
		case "TaskTypeJob":
			return X(`"Job"`)
		case "TaskTypeService":
			return X(`"Service"`)
		}
	}
	return e
}

func loopStmt(t *tr) func(ast.Stmt) ([]ast.Stmt, bool) {
	return func(s ast.Stmt) ([]ast.Stmt, bool) {
		switch s := s.(type) {
		case *ast.RangeStmt:
			if onlyLogs(s.Body) {
				return nil, true
			}
			if s.Value == nil {
				return nil, false
			}
			v := show(s.Value)
			switch show(s.X) {
			case "subgraph.Nodes":
				return []ast.Stmt{&ast.BlockStmt{List: t.unrollLoopExact([]string{"m.phase = c.node1", "m.phase = c.node2"}, s.Body)}}, true
			case "subgraph.Parents[taskName]":
				return []ast.Stmt{&ast.BlockStmt{List: t.unrollLoopExact([]string{v + " := c.node1", v + " := c.node2"}, s.Body)}}, true
			case "taskNames":
				return []ast.Stmt{&ast.BlockStmt{List: t.unrollLoopExact([]string{v + " := c.name"}, s.Body)}}, true
			}
		case *ast.DeclStmt:
			if strings.HasPrefix(show(s), "var failures ") {
				return nil, true
			}
		case *ast.SendStmt:
			bad("send in the main loop")
		case *ast.IfStmt:
			if a, ok := s.Init.(*ast.AssignStmt); ok && len(a.Lhs) == 2 && len(a.Rhs) == 1 && show(a.Rhs[0]) == "x.(childEvent)" && isIdent(a.Lhs[0], "_") {
				n := clone(s)
				n.Init = SS(show(a.Lhs[1]) + " := c.isChild")[0]
				n.Cond = rexpr(n.Cond, func(e ast.Expr) ast.Expr {
					if c, ok := e.(*ast.CallExpr); ok && show(c.Fun) == "lastRuns.fresh" {
						return X("c.fresh")
					}
					return e
				})
				if strings.Contains(show(n.Cond), "c.fresh") {
					return append(SS(G("assert m.pgens == 2")), t.stmt(n)...), true
				}
				return t.stmt(n), true
			}
		case *ast.GoStmt:
			fl, ok := s.Call.Fun.(*ast.FuncLit)
			if !ok {
				bad("go statement")
			}
			if strings.Contains(show(fl.Body), "p.Run(ctx") {
				a := show(&ast.CallExpr{Fun: X("f"), Args: s.Call.Args})
				if a != "f(node, runCtx, runCancel)" {
					bad("arguments of the task goroutine: %s", a)
				}
				return SS(G("assert m.wg == 1 && m.cancelSet && m.oldCancelled") + "\nm.started++"), true
			}
			if strings.Contains(show(fl.Body), "<-events") {
				return nil, true // drains the channels at shutdown
			}
		case *ast.AssignStmt:
			l, r := show(s.Lhs[0]), show(s.Rhs[0])
			switch {
			case r == "map[string]bool{}" || r == "map[string]int{}" || r == "make(chan struct{})" || l == "node":
				return nil, true
			case strings.HasPrefix(l, "remainingTasks[") && r == "true":
				return SS("m.addR = true"), true
			case strings.HasPrefix(l, "pendingTasks[") && r == "true":
				return SS("m.addP = true"), true
			case l == "parent":
				if r != "subgraph.Nodes[parentName]" {
					bad("parent lookup")
				}
				return SS("parent := parentName"), true
			case strings.HasPrefix(l, "parentGens["):
				if r != "subgraph.Nodes[parentName].getGen()" {
					bad("parent gens")
				}
				return SS("m.pgens++"), true
			case r == "context.WithCancel(ctx)":
				return SS("m.newCtx = true"), true
			case l == "failures" && strings.HasPrefix(r, "append(failures, node.Name"):
				return SS("m.fails++"), true
			}
		case *ast.ExprStmt:
			c, ok := s.X.(*ast.CallExpr)
			if !ok {
				return nil, false
			}
			switch f := show(c.Fun); f {
			case "cancel":
				return SS("m.cancelled = true"), true
			case "delete":
				switch show(c.Args[0]) + "," + show(c.Args[1]) {
				case "remainingTasks,node.Name":
					return SS("m.delR = true"), true
				case "pendingTasks,node.Name":
					return SS("m.delP = true"), true
				}
				bad("delete")
			case "lastRuns.record":
				return SS("m.recorded++"), true
			case "node.doCancel":
				return SS(G("assert !m.cancelSet") + "\nm.oldCancelled = true"), true
			case "node.setCancel":
				if show(c.Args[0]) != "runCancel" {
					bad("setCancel")
				}
				return SS(G("assert m.newCtx") + "\nm.cancelSet = true"), true
			case "wg.Add":
				return SS("m.wg += " + show(c.Args[0])), true
			case "wg.Wait":
				return SS("m.waited = true"), true
			case "close":
				return nil, true
			case "runLifecycleHook":
				a := t.expr(clone(c.Args[0]))
				t.checkCalls(a)
				return SS(G("assert m.waited") + "\nm.hook = " + show(a) + "\nm.hookCalls++"), true
			}
		}
		return nil, false
	}
}

const mPre = "\nrequires acc(m) && !m.addR && !m.addP && !m.delR && !m.delP && !m.cancelled && !m.oldCancelled && !m.newCtx && !m.cancelSet && !m.waited && !m.due && m.slept && m.pgens == 0 && m.recorded == 0 && m.wg == 0 && m.started == 0 && m.fails == 0 && m.hookCalls == 0 && m.consOK == 0 && m.consBad == 0\nensures acc(m)\n"

func mainLoop(p *pkg, fd *ast.FuncDecl, add func(string, func() string)) {
	for _, n := range []string{"isBlocked", "count"} {
		known[n] = true
	}
	add("main loop stubs", func() string { return loopPrelude })
	gen := func(name, params, results, spec string, rn []string, body func(t *tr) []ast.Stmt) string {
		t := &tr{inline: helpers(p), unroll: 3, maps: map[string]bool{}, exprRule: loopExpr, results: rn}
		t.stmtRule = loopStmt(t)
		b := body(t)
		if len(rn) == 0 {
			b = append(b, t.exits()...)
		}
		for i := len(t.defers) - 1; i >= 0; i-- {
			bad("defer")
		}
		return localise(strings.TrimSpace(mPre+spec)+"\nfunc "+name+"(m *M, c C"+params+") "+results+unghost(show(&ast.BlockStmt{List: b}))+"\n", loopPrelude, "m", "M", "c", "C")
	}
	clause := func(typ string) []ast.Stmt {
		return clone(find(fd, func(cc *ast.CaseClause) bool {
			for _, e := range cc.List {
				if show(e) == typ {
					return true
				}
			}
			return false
		})).Body
	}
	isNodes := func(s ast.Stmt) bool {
		r, ok := s.(*ast.RangeStmt)
		return ok && show(r.X) == "subgraph.Nodes" && !onlyLogs(r.Body)
	}
	split := func() (pre []ast.Stmt, loop *ast.RangeStmt, post []ast.Stmt) {
		l := clause("struct{}")
		for i, s := range l {
			if isNodes(s) {
				return l[:i], s.(*ast.RangeStmt), l[i+1:]
			}
		}
		bad("exit check: the loop over the nodes was not found")
		return
	}
	add("exit check: requested tasks", func() string {
		return gen("exitInit", "", "", "ensures m.addR && m.addP && !m.cancelled", nil, func(t *tr) []ast.Stmt {
			pre, _, _ := split()
			return t.list(pre)
		})
	})
	add("exit check: one node", func() string {
		return gen("exitNode", "", "", `ensures m.cancelled == (c.node1 == "failed" && c.policy == "Never")
ensures m.delR == (c.node1 == "succeeded" || c.node1 == "skipped" || ((c.node1 == "running" || c.node1 == "stalled") && c.typ == "Service"))
ensures m.delP == (m.delR && c.policy != "Always")
ensures m.graphCompleted == old(m.graphCompleted)`, nil, func(t *tr) []ast.Stmt {
			_, l, _ := split()
			return t.unrollLoopExact([]string{"m.phase = c.node1"}, l.Body)
		})
	})
	add("exit check: decision", func() string {
		return gen("exitDecision", "", "", `requires c.remainingEmpty || !c.pendingEmpty
ensures m.cancelled == c.pendingEmpty
ensures m.graphCompleted == (c.pendingEmpty || old(m.graphCompleted))
ensures !c.pendingEmpty ==> m.allRunning == c.remainingEmpty`, nil, func(t *tr) []ast.Stmt {
			_, _, post := split()
			return t.list(post)
		})
	})
	add("start decision", func() string {
		return gen("startDecision", "", "", `requires c.node1 != c.node2
ensures m.started == ((!blockedG(c.node1) && !blockedG(c.node2) && (!c.isChild || c.fresh)) ? 1 : 0)
ensures m.recorded == m.started && m.wg == m.started && m.oldCancelled == (m.started == 1)
ensures m.started == 1 ==> !m.allRunning && m.pgens == 2
ensures !m.cancelled`, nil, func(t *tr) []ast.Stmt {
			l := clause("childEvent")
			// the first statements get the task name out of the event
			i := 0
			for ; i < len(l); i++ {
				if strings.Contains(show(l[i]), "subgraph.Parents[taskName]") {
					break
				}
			}
			for ; i > 0; i-- {
				if a, ok := l[i-1].(*ast.AssignStmt); !ok || a.Tok != token.DEFINE {
					break
				}
			}
			return t.unrollLoopExact([]string{""}, &ast.BlockStmt{List: l[i:]})
		})
	})
	add("shutdown", func() string {
		return gen("shutdown", "", "(res error) ", `ensures m.waited && (res != nil) == (c.node1 == "failed" || c.node2 == "failed")
ensures m.hookCalls == 1 && m.hook == ((c.node1 == "failed" || c.node2 == "failed") ? c.onFailure : (m.graphCompleted ? c.onSuccess : ""))
ensures m.graphCompleted == old(m.graphCompleted)`, []string{"res"}, func(t *tr) []ast.Stmt {
			cc := clone(find(fd, func(cc *ast.CommClause) bool {
				return cc.Comm != nil && show(cc.Comm) == "<-ctx.Done()" && strings.Contains(show(&ast.BlockStmt{List: cc.Body}), "wg.Wait()")
			}))
			return t.list(cc.Body)
		})
	})
	probeUnits(p, add, gen)
}

func probeUnits(p *pkg, add func(string, func() string), gen func(name, params, results, spec string, rn []string, body func(t *tr) []ast.Stmt) string) {
	var http *ast.FuncLit
	get := func() *ast.FuncDecl {
		d := p.funcs["probeLoop"]
		if d == nil {
			bad("probeLoop not found")
		}
		d = clone(d)
		n := paramNames(d.Type)
		if len(n) != 3 {
			bad("probeLoop parameters")
		}
		subst(d.Body, map[string]ast.Expr{n[0]: X("ctx"), n[1]: X("probe"), n[2]: X("callback")})
		return d
	}
	outcome := func(l, tok string) []ast.Stmt {
		return SS(G("assert m.slept") + "\n" + l + " " + tok + " nondetErr()\nif " + l + " == nil { m.consOK++; m.consBad = 0 } else { m.consBad++; m.consOK = 0 }\nm.slept = false\nm.due = m.consOK == c.st || m.consBad == c.ft")
	}
	add("probe loop", func() string {
		return gen("probeLoopU", "", "", `requires 1 <= c.st && c.st <= 2 && 1 <= c.ft && c.ft <= 2`, nil, func(t *tr) []ast.Stmt {
			t.stmtRule = func(s ast.Stmt) ([]ast.Stmt, bool) {
				switch s := s.(type) {
				case *ast.SelectStmt:
					var def []ast.Stmt
					for _, x := range s.Body.List {
						cc := x.(*ast.CommClause)
						if cc.Comm == nil {
							def = cc.Body
						} else if show(cc.Comm) != "<-ctx.Done()" || len(cc.Body) != 1 || show(cc.Body[0]) != "return" {
							bad("select in probeLoop")
						}
					}
					return append(SS("if nondet() { return }"), t.list(def)...), true
				case *ast.IfStmt:
					if a, ok := s.Init.(*ast.AssignStmt); ok && (show(a.Rhs[0]) == "probe.TCPSocket" || show(a.Rhs[0]) == "probe.HTTPGet") {
						n := &ast.IfStmt{Cond: X("nondet()"), Body: t.block(s.Body)}
						if s.Else != nil {
							n.Else = &ast.BlockStmt{List: t.stmt(s.Else)}
						}
						return []ast.Stmt{n}, true
					}
				case *ast.AssignStmt:
					c, ok := s.Rhs[0].(*ast.CallExpr)
					if !ok {
						return nil, false
					}
					switch show(c.Fun) {
					case "net.Dial", "net.DialTimeout":
						return outcome(show(s.Lhs[1]), s.Tok.String()), true
					case "probe.GetInitialDelay", "probe.GetPeriod":
						return nil, true
					}
					if fl, ok := c.Fun.(*ast.FuncLit); ok {
						http = fl
						return outcome(show(s.Lhs[0]), s.Tok.String()), true
					}
				case *ast.ExprStmt:
					c, ok := s.X.(*ast.CallExpr)
					if !ok {
						return nil, false
					}
					switch show(c.Fun) {
					case "panic":
						return SS(G("assume false")), true
					case "time.Sleep":
						if x := show(c.Args[0]); x == "initialDelay" || x == "probe.GetInitialDelay()" {
							return nil, true
						}
						return SS(G("assert !m.due") + "\nm.slept = true"), true
					case "callback":
						switch show(c.Args[0]) {
						case "true":
							return SS(G("assert m.consOK == c.st") + "\nm.due = false"), true
						case "false":
							return SS(G("assert m.consBad == c.ft") + "\nm.due = false"), true
						}
						bad("callback argument")
					}
				}
				return nil, false
			}
			t.exprRule = func(e ast.Expr) ast.Expr {
				if c, ok := e.(*ast.CallExpr); ok {
					switch show(c.Fun) {
					case "probe.GetSuccessThreshold":
						return X("c.st")
					case "probe.GetFailureThreshold":
						return X("c.ft")
					}
				}
				return e
			}
			return t.list(get().Body.List)
		})
	})
	add("HTTP probe", func() string {
		return gen("httpProbe", ", getErr error, status int", "(res error) ", "ensures (res != nil) == (getErr != nil || status >= 300)", []string{"res"}, func(t *tr) []ast.Stmt {
			if http == nil {
				bad("the HTTP probe was not found")
			}
			t.stmtRule = func(s ast.Stmt) ([]ast.Stmt, bool) {
				switch s := s.(type) {
				case *ast.DeferStmt:
					if show(s.Call.Fun) == "resp.Body.Close" {
						return nil, true
					}
				case *ast.AssignStmt:
					if c, ok := s.Rhs[0].(*ast.CallExpr); ok && show(c.Fun) == "http.Get" {
						return SS(show(s.Lhs[1]) + " := getErr"), true
					} else if ok && show(c.Fun) == "io.ReadAll" {
						return nil, true
					}
				}
				return nil, false
			}
			t.exprRule = func(e ast.Expr) ast.Expr {
				if show(e) == "resp.StatusCode" {
					return X("status")
				}
				return e
			}
			return t.list(clone(http.Body).List)
		})
	})
}
