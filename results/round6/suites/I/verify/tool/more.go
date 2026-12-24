package main

// more.go: the order of the environment lists, the lines of an env file, and
// the use of the locks. locks gives a list of the events of each method, in
// the order of the text: it does not follow branches.

import (
	"go/ast"
	"go/token"
	"strings"
)

func environ(r0 *rw, fd *ast.FuncDecl, name string, emit func(string, string)) {
	r := &rw{f: r0.f}
	r.sub = func(e ast.Expr) (string, bool) {
		if c, ok := e.(*ast.CallExpr); ok {
			switch path(c.Fun) {
			case "spec.Environ":
				return `xList("spec")`, true
			case "task.Environ":
				return `xList("task")`, true
			case "s.Envfile.Environ", "t.Envfile.Environ":
				return `xList("file")`, true
			case "s.Env.Environ", "t.Env.Environ":
				return `xList("env")`, true
			}
		}
		return "", false
	}
	r.stmt = func(_ *rw, s ast.Stmt) (string, bool) {
		if t, ok := s.(*ast.ReturnStmt); ok && len(t.Results) == 2 {
			if c, n := call(t.Results[0]); c != nil && n == "append" && path(c.Args[0]) != "" {
				x := path(c.Args[0])
				return x + " = " + r.expr(c) + "\nreturn " + x + ", " + r.expr(t.Results[1]), true
			}
		}
		return "", false
	}
	emit("xList", "func xList(x string) ([]string, error) {\nreturn []string{x}, nil\n}")
	emit(name, "func "+name+"() ([]string, error) {\n"+r.block(fd.Body.List)+"}")
}

func envfile(r0 *rw, fd *ast.FuncDecl, emit func(string, string)) {
	r := &rw{f: r0.f}
	r.sub = func(e ast.Expr) (string, bool) {
		if c, ok := e.(*ast.CallExpr); ok && strings.HasSuffix(path(c.Fun), ".Text") {
			return "xl", true
		}
		return "", false
	}
	r.stmt = func(_ *rw, s ast.Stmt) (string, bool) { return "", false }
	for i, s := range fd.Body.List {
		l, ok := s.(*ast.ForStmt)
		if !ok || l.Cond == nil || !strings.Contains(r.src(l.Cond), ".Scan()") {
			continue
		}
		v := ""
		for _, s := range fd.Body.List[i+1:] {
			if t, ok := s.(*ast.ReturnStmt); ok {
				v = path(t.Results[0])
			}
		}
		emit("xEnvLines", "func xEnvLines(lines []string) []string {\n"+v+" := []string{}\nfor _, xl := range lines {\n"+r.block(l.Body.List)+"}\nreturn "+v+"\n}")
	}
}

func locks(p *pkg, emit func(string, string)) {
	guarded := map[string]map[string]bool{
		"TaskNode.":  {"Phase": true, "Message": true, "gen": true, "cancel": true},
		"logWriter.": {"buffer": true},
	}
	var ev []string
	for _, f := range p.files {
		for _, d := range f.af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil || guarded[recvName(fd)] == nil || len(fd.Recv.List[0].Names) == 0 {
				continue
			}
			recv, fields := fd.Recv.List[0].Names[0].Name, guarded[recvName(fd)]
			ev = append(ev, "method", fd.Name.Name)
			writes := map[ast.Node]bool{}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.DeferStmt:
					if isLock(n) {
						ev = append(ev, "defer")
						return false
					}
				case *ast.ExprStmt:
					if isLock(n) {
						ev = append(ev, n.X.(*ast.CallExpr).Fun.(*ast.SelectorExpr).Sel.Name)
						return false
					}
				case *ast.AssignStmt:
					if n.Tok != token.DEFINE {
						for _, l := range n.Lhs {
							writes[l] = true
						}
					}
				case *ast.IncDecStmt:
					writes[n.X] = true
				case *ast.CallExpr: // lw.buffer.Reset()
					if s, ok := n.Fun.(*ast.SelectorExpr); ok {
						if _, ok := s.X.(*ast.SelectorExpr); ok && fields["buffer"] {
							writes[s.X] = true
						}
					}
				case *ast.SelectorExpr:
					if path(n.X) == recv && fields[n.Sel.Name] {
						if writes[n] {
							ev = append(ev, "write")
						} else {
							ev = append(ev, "read")
						}
					}
				}
				return true
			})
		}
	}
	emit("xLocks", `func xLocks() []string {
	return []string{"`+strings.Join(ev, `", "`)+`"}
}`)
}
