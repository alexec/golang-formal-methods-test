package main

// dag.go: DAG.findCycle and DAG.Subgraph use a closure that calls itself and
// maps of slices, which go2lean does not have. lift makes from the CURRENT text
// a top-level function for the closure, with the variables that both share in
// one struct (xSt...), one copy for each depth of the recursion (go2lean 0.9.0
// has no recursion; the graphs of Checks.lean have 3 nodes, and depth 6 is a panic) and the edges as a list. The statements are the text of the source.

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

func lift(r0 *rw, fd *ast.FuncDecl, name string, emit func(string, string)) {
	if fd.Recv == nil || len(fd.Recv.List[0].Names) == 0 {
		return
	}
	recv := fd.Recv.List[0].Names[0].Name
	f := r0.f
	st := map[string]string{} // shared variables -> type
	var order []string
	consts := ""
	closure := ""
	var lit *ast.FuncLit
	for _, s := range fd.Body.List {
		switch s := s.(type) {
		case *ast.DeclStmt:
			g := s.Decl.(*ast.GenDecl)
			if g.Tok == token.CONST {
				consts += r0.src(s) + "\n"
				continue
			}
			for _, sp := range g.Specs {
				v, ok := sp.(*ast.ValueSpec)
				if !ok || v.Type == nil {
					continue
				}
				if _, ok := v.Type.(*ast.FuncType); ok {
					closure = v.Names[0].Name
					continue
				}
				for _, id := range v.Names {
					st[id.Name] = r0.src(v.Type)
					order = append(order, id.Name)
				}
			}
		case *ast.AssignStmt:
			if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
				continue
			}
			if l, ok := s.Rhs[0].(*ast.FuncLit); ok {
				if path(s.Lhs[0]) == closure {
					lit = l
				}
				continue
			}
			t := ""
			if c, n := call(s.Rhs[0]); c != nil && n == "make" {
				t = r0.src(c.Args[0])
			} else if c, ok := s.Rhs[0].(*ast.CompositeLit); ok {
				t = r0.src(c.Type)
			}
			if t != "" && s.Tok == token.DEFINE {
				st[path(s.Lhs[0])] = t
				order = append(order, path(s.Lhs[0]))
			}
		}
	}
	if lit == nil || len(lit.Type.Params.List) != 1 {
		return // go2lean then reports the original function
	}
	r := &rw{f: f}
	fuel := ""
	r.sub = func(e ast.Expr) (string, bool) {
		switch e := e.(type) {
		case *ast.Ident:
			if st[e.Name] != "" {
				return "s." + e.Name, true
			}
		case *ast.SelectorExpr:
			if path(e) == recv+".Nodes" {
				return "nodes", true
			}
		case *ast.IndexExpr:
			switch path(e.X) {
			case recv + ".Children":
				return "xAdj(edges, " + r.expr(e.Index) + ", true)", true
			case recv + ".Parents":
				return "xAdj(edges, " + r.expr(e.Index) + ", false)", true
			}
		case *ast.BinaryExpr:
			if id, ok := e.X.(*ast.Ident); ok && path(e.Y) == "nil" && lit.Type.Results != nil {
				if e.Op == token.NEQ {
					return "len(" + r.expr(id) + ") > 0", true
				}
				return "len(" + r.expr(id) + ") == 0", true
			}
		case *ast.CallExpr:
			switch path(e.Fun) {
			case closure:
				return "x" + name + "Visit" + fuel + "(edges, s, " + r.expr(e.Args[0]) + ")", true
			case "make":
				if _, ok := e.Args[0].(*ast.MapType); ok {
					return r.src(e.Args[0]) + "{}", true
				}
			case "append":
				if sl, ok := e.Args[0].(*ast.SliceExpr); ok && len(e.Args) == 2 && sl.High == nil && sl.Low != nil {
					return "xTail(" + r.expr(sl.X) + ", " + r.expr(sl.Low) + ", " + r.expr(e.Args[1]) + ")", true
				}
			}
		}
		return "", false
	}
	r.stmt = func(_ *rw, s ast.Stmt) (string, bool) {
		switch s := s.(type) {
		case *ast.DeclStmt:
			return "", true
		case *ast.AssignStmt:
			if hasLit(s) {
				return "", true
			}
			if s.Tok == token.DEFINE && len(s.Lhs) == 1 && st[path(s.Lhs[0])] != "" {
				return "s." + path(s.Lhs[0]) + " = " + r.expr(s.Rhs[0]), true
			}
		case *ast.RangeStmt:
			if path(s.X) == recv+".Nodes" && s.Value == nil && s.Key != nil {
				return "for _, " + r.src(s.Key) + " := range nodes {\n" + r.block(s.Body.List) + "}", true
			}
		}
		return "", false
	}
	res := func(t *ast.FuncType) string {
		if t.Results == nil {
			return ""
		}
		return r.src(t.Results)
	}
	b := "type xSt" + name + " struct {\n"
	for _, v := range order {
		b += v + " " + st[v] + "\n"
	}
	b += "}\n\n"
	const depth = 6
	for i := 0; i < depth; i++ {
		b += "func x" + name + "Visit" + strconv.Itoa(i) + "(edges []xEdge, s *xSt" + name + ", " + r.src(lit.Type.Params.List[0]) + ") " + res(lit.Type) + " {\n"
		if i == 0 {
			b += "panic(\"the search is too deep\")\n}\n\n"
			continue
		}
		fuel = strconv.Itoa(i - 1)
		b += consts + r.block(lit.Body.List) + "}\n\n"
	}
	fuel = strconv.Itoa(depth - 1)
	ps := "nodes []string, edges []xEdge"
	if n := fd.Type.Params; n != nil && len(n.List) > 0 {
		ps += ", " + r.src(n)[1:len(r.src(n))-1]
	}
	b += "func x" + name + "(" + ps + ") " + res(fd.Type) + " {\n" + consts + "s := &xSt" + name + "{}\n" + r.block(fd.Body.List) + "}"
	b = strings.Replace(b, "return s.visited\n", "return maps.Clone(s.visited)\n", 1)
	emit("xEdge", `type xEdge struct{ from, to string }

func xAdj(edges []xEdge, name string, children bool) []string {
	var l []string
	for _, e := range edges {
		if children && e.from == name {
			l = append(l, e.to)
		}
		if !children && e.to == name {
			l = append(l, e.from)
		}
	}
	return l
}

func xTail(l []string, from int, last string) []string {
	var t []string
	for i, x := range l {
		if i >= from {
			t = append(t, x)
		}
	}
	t = append(t, last)
	return t
}`)
	emit("x"+name, b)
}
