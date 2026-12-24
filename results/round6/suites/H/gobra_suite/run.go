package main

// Slices of RunSubgraph: the task goroutine, the probe callbacks, the restart
// decision, the exit decision of the main loop, the start decision, shutdown.

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"
)

func find[T ast.Node](n ast.Node, ok func(T) bool) (r T) {
	found := false
	ast.Inspect(n, func(x ast.Node) bool {
		if v, is := x.(T); is && !found && ok(v) {
			r, found = v, true
		}
		return !found
	})
	if !found {
		bad("a part of RunSubgraph was not found (%T)", r)
	}
	return
}

const worldAcc = "acc(w) && acc(cx) && acc(sm)"

// world rules: the engine's effects become updates of w, cx and sm

func worldExpr(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.CallExpr:
		switch f := show(e.Fun); f {
		case "ctx.Err":
			return X("ctxErr(cx)")
		case "errors.Is":
			if show(e.Args[0]) == "ctxErr(cx)" && show(e.Args[1]) == "context.Canceled" {
				return X("(ctxErr(cx) != nil)")
			}
		case "t.Skip", "node.Task.Skip":
			return X("cfg.skip")
		case "slices.Contains":
			if show(e.Args[0]) == "tasksToSkip" && show(e.Args[1]) == "cfg.Name" {
				return X("cfg.inSkip")
			}
		case "t.GetRestartPolicy", "node.Task.GetRestartPolicy":
			return X("cfg.policy")
		case "t.GetType", "node.Task.GetType":
			return X("cfg.typ")
		case "t.GetOnSuccess", "node.Task.GetOnSuccess":
			return X("cfg.onSuccess")
		case "t.GetOnFailure", "node.Task.GetOnFailure":
			return X("cfg.onFailure")
		case "sema.Acquire":
			return X("semaAcquire(cx, sm, sema, " + show(e.Args[1]) + ")")
		case "util.GetMutex", "semaphores.Get":
			return e.Args[0]
		case "node.getPhase":
			return X("w.phase")
		}
	case *ast.SelectorExpr:
		switch show(e) {
		case "node.Name":
			return X("cfg.Name")
		case "t.Mutex", "t.Semaphore", "t.Log":
			return X("cfg." + e.Sel.Name)
		}
	case *ast.BinaryExpr:
		if s := show(e.X); (s == "t.Ports" || s == "len(t.Ports)") && (e.Op == token.NEQ || e.Op == token.GTR) {
			return X("cfg.hasPorts")
		}
	case *ast.Ident:
		switch e.Name {
		case "TaskTypeJob":
			return X(`"Job"`)
		case "TaskTypeService":
			return X(`"Service"`)
		}
	}
	return e
}

func world(t *tr, probes map[string]string) {
	t.exprRule = worldExpr
	probeKind := ""
	t.stmtRule = func(s ast.Stmt) ([]ast.Stmt, bool) {
		switch s := s.(type) {
		case *ast.SendStmt:
			if show(s.Chan) != "events" {
				bad("send to %s", show(s.Chan))
			}
			v := show(t.expr(clone(s.Value)))
			switch {
			case v == "poisonPill":
				return SS("w.pillDue = false"), true
			case v == "cfg.Name" || v == "taskName":
				return SS(G("assert w.restartWaits > w.restarts") + "\nw.restarts++"), true
			case strings.HasPrefix(v, "childEvent("):
				c := strings.TrimSuffix(strings.TrimPrefix(v, "childEvent("), ")")
				return SS(G(`assert w.gen > 0 && w.nodeMu && (w.phase == "succeeded" || w.phase == "skipped" || (w.phase == "running" && cfg.typ == "Service"))`) +
					"\nif " + c + " == cfg.child1 { w.q1++ } else if " + c + " == cfg.child2 { w.q2++ } else { " + G("assert false") + " }"), true
			}
			bad("event %s", v)
		case *ast.GoStmt:
			if show(s.Call.Fun) == "probeLoop" && len(s.Call.Args) == 3 && probeKind != "" {
				probes[probeKind] = show(s.Call.Args[2])
				return SS("w." + probeKind + "++"), true
			}
			bad("go statement")
		case *ast.IfStmt:
			if a, ok := s.Init.(*ast.AssignStmt); ok && len(a.Rhs) == 1 {
				k := map[string]string{"t.GetLivenessProbe()": "live", "t.GetReadinessProbe()": "ready"}[show(a.Rhs[0])]
				if k != "" && show(s.Cond) == show(a.Lhs[0])+" != nil" && s.Else == nil {
					save := probeKind
					probeKind = k
					b := t.block(s.Body)
					probeKind = save
					return []ast.Stmt{&ast.IfStmt{Cond: X("cfg." + k), Body: b}}, true
				}
				if len(a.Lhs) == 2 && show(a.Rhs[0]) == "subgraph.Nodes[child]" {
					n := clone(s)
					n.Init = SS(show(a.Lhs[1]) + " := cfg.childIn")[0]
					return t.stmt(n), true
				}
			}
		case *ast.RangeStmt:
			if x := show(s.X); x == "subgraph.Children[node.Name]" && s.Value != nil {
				v := show(s.Value)
				return []ast.Stmt{&ast.BlockStmt{List: t.unrollLoopExact([]string{v + " := cfg.child1", v + " := cfg.child2"}, s.Body)}}, true
			}
		case *ast.SelectStmt:
			var other []ast.Stmt
			var done []ast.Stmt
			for _, c := range s.Body.List {
				cc := c.(*ast.CommClause)
				if cc.Comm == nil {
					bad("select default")
				}
				switch x := show(cc.Comm); {
				case x == "<-ctx.Done()":
					done = append(SS(G("ghost doneCase_ := true")), t.list(cc.Body)...)
				case strings.HasPrefix(x, "<-time.After("):
					other = append(SS("w.restartWaits++"), t.list(cc.Body)...)
				default:
					bad("select case %s", x)
				}
			}
			if done == nil {
				return []ast.Stmt{&ast.BlockStmt{List: other}}, true
			}
			return []ast.Stmt{&ast.IfStmt{Cond: X("ctxErr(cx) != nil"), Body: &ast.BlockStmt{List: append(SS("w.restartWaits += 0"), done[1:]...)},
				Else: &ast.BlockStmt{List: other}}}, true
		case *ast.DeclStmt:
			if x := show(s); strings.HasPrefix(x, "var out io.Writer") {
				return nil, true
			}
		case *ast.AssignStmt:
			l, r := show(s.Lhs[0]), ""
			if c, ok := s.Rhs[0].(*ast.CallExpr); ok {
				r = show(c.Fun)
			}
			switch {
			case l == "out" || r == "log.New" || r == "funcWriter" || r == "proc.New" || l == "t" && show(s.Rhs[0]) == "node.Task":
				return nil, true
			case r == "os.Create" && len(s.Lhs) == 2:
				return SS(show(s.Lhs[1]) + " " + s.Tok.String() + " nondetErr()\nw.fileOpen = " + show(s.Lhs[1]) + " == nil"), true
			case r == "p.Run":
				if show(s.Rhs[0].(*ast.CallExpr).Args[0]) != "ctx" {
					bad("p.Run does not use ctx")
				}
				return SS(G("assert w.nodeMu && w.wg == 1 && w.fileOpen && !w.pillDue") + "\n" +
					G(`assert cfg.Mutex != "" ==> w.mutexHeld && w.mutexKey == cfg.Mutex`) + "\n" +
					G(`assert cfg.Semaphore != "" ==> sm.held == 1 && sm.key == cfg.Semaphore`) + "\n" +
					l + " " + s.Tok.String() + " procRun(cx)\nw.runs++\nw.runErr = " + l + " != nil\nw.genAtRun = w.gen\nw.runPhase = w.phase"), true
			}
		case *ast.ExprStmt:
			c, ok := s.X.(*ast.CallExpr)
			if !ok {
				return nil, false
			}
			switch f := show(c.Fun); f {
			case "node.mu.Lock":
				return SS(G("assert !w.nodeMu") + "\nw.nodeMu = true"), true
			case "node.mu.Unlock":
				return SS(G("assert w.nodeMu") + "\nw.nodeMu = false"), true
			case "node.setStatus":
				return SS(G("assert w.nodeMu") + "\nw.phase = " + show(t.expr(clone(c.Args[0]))) + "\nw.nStatus++\nw.pillDue = true"), true
			case "node.nextGen":
				return SS("w.gen++"), true
			case "sendStatus":
				return SS("w.nSent++"), true
			case "cancel":
				return SS("cx.done = true"), true
			case "wg.Done":
				return SS("w.wg--"), true
			case "mu.Lock":
				return SS(G("assert !w.mutexHeld") + "\nw.mutexHeld = true\nw.mutexKey = mu"), true
			case "mu.Unlock":
				return SS(G("assert w.mutexHeld") + "\nw.mutexHeld = false"), true
			case "sema.Release":
				n := show(c.Args[0])
				return SS(G("assert sm.held >= %s", n) + "\nsm.held -= " + n), true
			case "file.Close":
				return SS("w.fileOpen = false"), true
			case "runLifecycleHook":
				a := t.expr(clone(c.Args[0]))
				t.checkCalls(a)
				return SS(G("assert !w.pillDue && w.nodeMu") + "\nw.hook = " + show(a) + "\nw.hookCalls++"), true
			}
			if x, ok := c.Fun.(*ast.SelectorExpr); ok && x.Sel.Name == "Reset" && strings.HasPrefix(show(x.X), "stallTimers[") {
				return SS("w.nReset++"), true
			}
		}
		return nil, false
	}
}

// unrollLoopExact runs the body once for each binding, no cut.
func (t *tr) unrollLoopExact(binds []string, body *ast.BlockStmt) []ast.Stmt {
	return t.unrollLoop(len(binds), func(j int) ([]ast.Stmt, string, []ast.Stmt) {
		if j == len(binds) {
			return nil, "false", nil
		}
		return nil, "true", SS(binds[j])
	}, body, nil)
}

const runPre = `
requires acc(w) && acc(cx) && acc(sm) && sm.held == 0
requires cfg.child1 != cfg.child2
requires w.phase == "old" && !w.nodeMu && !w.mutexHeld && !w.fileOpen && !w.pillDue && !w.runErr && w.wg == 1
requires w.nStatus == 0 && w.nReset == 0 && w.nSent == 0 && w.gen == 0 && w.genAtRun == 0 && w.q1 == 0 && w.q2 == 0 && w.runs == 0
requires w.hookCalls == 0 && w.restarts == 0 && w.restartWaits == 0 && w.live == 0 && w.ready == 0
`

const runPost = `
ensures acc(w) && acc(cx) && acc(sm)
ensures !w.nodeMu && !w.mutexHeld && sm.held == 0 && !w.fileOpen && w.wg == 0 && !w.pillDue && cx.done
ensures w.nReset >= w.nStatus && w.nSent >= w.nStatus
ensures old(cx.done) ==> w.nStatus == 0 && w.runs == 0 && w.gen == 0 && w.hookCalls == 0
ensures w.nStatus == 0 ==> old(w.phase) == w.phase && w.runs == 0 && w.gen == 0 && w.hookCalls == 0 && w.restarts == 0
ensures w.nStatus > 0 ==> w.phase == "skipped" || w.phase == "succeeded" || w.phase == "failed" || w.phase == "cancelled"
ensures w.q1 == (cfg.childIn ? w.gen : 0) && w.q2 == w.q1
ensures w.runs <= 1 && w.hookCalls <= 1
ensures w.nStatus > 0 ==> (w.phase == "skipped") == (cfg.skip || cfg.inSkip)
ensures w.phase == "skipped" ==> w.runs == 0 && w.gen == 1 && w.hookCalls == 0
ensures w.phase == "succeeded" ==> w.runs == 1 && !w.runErr && w.gen == w.genAtRun + 1
ensures w.phase == "failed" && w.runs == 1 ==> w.gen == w.genAtRun
ensures w.phase == "failed" && w.runs == 0 && !(cfg.typ == "Service" && !cfg.hasPorts) ==> w.gen == 0
ensures w.phase == "cancelled" ==> w.hookCalls == 0 && w.restartWaits == 0 && w.gen == w.genAtRun
ensures w.runs == 1 && w.phase == "failed" ==> w.runErr
ensures w.runs == 0 && w.phase == "failed" ==> w.hookCalls == 0 && w.restarts == 0
ensures w.runs == 1 && (w.phase == "failed" || w.phase == "succeeded") ==> w.hookCalls == 1 && w.hook == (w.runErr ? cfg.onFailure : cfg.onSuccess)
ensures w.runs == 1 ==> w.live == (cfg.live ? 1 : 0) && w.ready == (cfg.ready ? 1 : 0)
ensures w.runs == 1 ==> w.genAtRun == (cfg.typ == "Service" && !cfg.hasPorts ? 1 : 0)
ensures w.runs == 1 ==> w.runPhase == (cfg.typ == "Service" && cfg.hasPorts ? "starting" : "running")
ensures w.runs == 1 && w.phase == "failed" && cfg.policy == "Never" ==> w.restartWaits == 0
ensures w.runs == 1 && w.phase == "succeeded" && cfg.policy != "Always" ==> w.restartWaits == 0
ensures w.restarts == w.restartWaits
`

func runUnits(p *pkg) (ps []piece, und []string) {
	add := func(name string, f func() string) {
		var s string
		if err := try(func() { s = f() }); err != nil {
			und = append(und, name+": "+err.Error())
			return
		}
		ps = append(ps, piece{name: name, text: s})
	}
	fd := p.funcs["RunSubgraph"]
	if fd == nil {
		return nil, []string{"RunSubgraph not found"}
	}
	// the hook choice is checked with the getters; here only its contract is used
	const hooks = "ensures r == (failed ? f : s)\nfunc ForTask(failed bool, s string, f string) (r string)\n" +
		"ensures r == (failed ? f : (completed ? s : \"\"))\nfunc ForGraph(failed bool, completed bool, s string, f string) (r string)\n"
	ps = append(ps, piece{name: "hook stubs", text: hooks})
	known["ForTask"], known["ForGraph"] = true, true

	var lit *ast.FuncLit
	if err := try(func() {
		g := find(fd, func(g *ast.GoStmt) bool {
			l, ok := g.Call.Fun.(*ast.FuncLit)
			if !ok {
				return false
			}
			return strings.Contains(show(l.Body), "p.Run(ctx")
		})
		lit = clone(g.Call.Fun.(*ast.FuncLit))
		// parameters by type
		m := map[string]ast.Expr{}
		for _, f := range lit.Type.Params.List {
			c := map[string]string{"*TaskNode": "node", "context.Context": "ctx", "context.CancelFunc": "cancel", "func()": "cancel"}[show(f.Type)]
			for _, n := range f.Names {
				if c != "" && n.Name != c {
					m[n.Name] = X(c)
				}
			}
		}
		if len(m) > 0 {
			subst(lit.Body, m)
		}
	}); err != nil {
		und = append(und, "task run: "+err.Error())
		mainLoop(p, fd, add)
		return ps, und
	}
	probes := map[string]string{}
	var closures map[string]*ast.FuncLit
	fn := func(name, params, pre, post string, body func(t *tr) []ast.Stmt) string {
		t := &tr{inline: helpers(p), unroll: 2, maps: map[string]bool{}}
		delete(t.inline, "color")
		world(t, probes)
		b := body(t)
		b = append(b, t.exits()...)
		var ds []ast.Stmt
		for i := range t.defers {
			ds = append(ds, SS(fmt.Sprintf("defer%d_ := false", i))...)
		}
		closures = t.inline
		return localise(strings.TrimSpace(pre+post)+"\nfunc "+name+"(w *World, cx *Ctx, sm *Sema, cfg Cfg"+params+") "+
			unghost(show(&ast.BlockStmt{List: append(ds, b...)}))+"\n", prelude, "w", "World", "cfg", "Cfg")
	}
	run := func(t *tr) []ast.Stmt { return t.list(clone(lit.Body).List) }
	add("task run: locks", func() string {
		return fn("taskRunLocks", "", runPre+`requires !cfg.skip && !cfg.inSkip && !cfg.live && !cfg.ready && cfg.typ == "Job" && cfg.policy == "Never" && !cfg.hasPorts`+"\n", runPost, run)
	})
	add("task run: phases", func() string {
		return fn("taskRunPhases", "", runPre+`requires cfg.Mutex == "" && cfg.Semaphore == "" && !cfg.live && !cfg.ready && cfg.childIn && (cfg.typ == "Service" || (cfg.typ == "Job" && !cfg.hasPorts))`+"\n", runPost, run)
	})
	add("task run: probes", func() string {
		return fn("taskRunProbes", "", runPre+`requires cfg.Mutex == "" && cfg.Semaphore == "" && !cfg.skip && !cfg.inSkip && cfg.typ == "Service" && cfg.hasPorts && cfg.policy == "Never" && cfg.childIn`+"\n", runPost, run)
	})
	cl := closures
	const cbPre = "\nrequires " + worldAcc + ` && w.nodeMu && cfg.typ == "Service" && !w.pillDue && cfg.child1 != cfg.child2 && w.gen == 0 && w.q1 == 0 && w.q2 == 0 && w.nStatus == 0 && w.nReset == 0 && w.nSent == 0 && w.phase == "starting"
ensures ` + worldAcc + ` && !w.pillDue && w.nReset >= w.nStatus && w.nSent >= w.nStatus && w.hookCalls == old(w.hookCalls) && w.restarts == old(w.restarts)
ensures w.q1 == (cfg.childIn ? w.gen : 0) && w.q2 == w.q1
`
	cb := func(kind, post string) {
		add("probe callback: "+kind, func() string {
			f := cl[probes[kind]]
			if f == nil {
				bad("callback not found")
			}
			n := paramNames(f.Type)
			if len(n) != 2 {
				bad("callback parameters")
			}
			return fn("callback_"+kind, ", "+n[0]+" bool, "+n[1]+" error", cbPre, strings.ReplaceAll(post, "$1", n[0]), func(t *tr) []ast.Stmt {
				for k, v := range cl {
					t.inline[k] = v
				}
				return t.list(clone(f.Body).List)
			})
		})
	}
	cb("live", `ensures !$1 ==> w.phase == "failed" && cx.done && w.gen == 0
ensures $1 ==> w.phase == old(w.phase) && w.gen == 0 && cx.done == old(cx.done)`)
	cb("ready", `ensures !$1 ==> w.phase == "failed" && cx.done && w.gen == 0
ensures $1 ==> w.phase == "running" && w.gen == 1 && cx.done == old(cx.done)`)
	mainLoop(p, fd, add)
	return
}
