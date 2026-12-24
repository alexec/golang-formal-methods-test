package main

// Generic part of the translator: it parses the current sources and rewrites
// functions to the Gobra subset. Anything it does not know is "unsupported".

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type unsupported struct{ msg string }

func bad(f string, a ...any) { panic(unsupported{fmt.Sprintf(f, a...)}) }

var fset = token.NewFileSet()

func show(n any) string {
	var b bytes.Buffer
	if err := printer.Fprint(&b, token.NewFileSet(), n); err != nil {
		bad("print: %v", err)
	}
	return b.String()
}

type pkg struct {
	funcs map[string]*ast.FuncDecl
	types map[string]*ast.TypeSpec
	vals  []*ast.GenDecl
}

func load(dir string) *pkg {
	p := &pkg{funcs: map[string]*ast.FuncDecl{}, types: map[string]*ast.TypeSpec{}}
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	sort.Strings(files)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		af, err := parser.ParseFile(fset, f, src, parser.SkipObjectResolution)
		if err != nil {
			fmt.Println("PARSE", err)
			continue
		}
		for _, d := range af.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				p.funcs[declName(d)] = d
			case *ast.GenDecl:
				if d.Tok == token.CONST || d.Tok == token.VAR {
					p.vals = append(p.vals, d)
				}
				for _, s := range d.Specs {
					if ts, ok := s.(*ast.TypeSpec); ok {
						p.types[ts.Name.Name] = ts
					}
				}
			}
		}
	}
	return p
}

func baseType(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return baseType(e.X)
	case *ast.IndexExpr:
		return baseType(e.X)
	case *ast.Ident:
		return e.Name
	}
	return "?"
}

func declName(d *ast.FuncDecl) string {
	if d.Recv != nil && len(d.Recv.List) == 1 {
		return baseType(d.Recv.List[0].Type) + "." + d.Name.Name
	}
	return d.Name.Name
}

// ---- AST helpers (reflection based: clone, map expressions)

func clone[T any](n T) T {
	v := cloneV(reflect.ValueOf(&n).Elem())
	return v.Interface().(T)
}

func cloneV(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		r := reflect.New(v.Type()).Elem()
		r.Set(cloneV(v.Elem()))
		return r
	case reflect.Ptr:
		if v.IsNil() || v.Type() == reflect.TypeOf((*ast.Object)(nil)) || v.Type() == reflect.TypeOf((*ast.CommentGroup)(nil)) {
			return reflect.Zero(v.Type())
		}
		r := reflect.New(v.Type().Elem())
		r.Elem().Set(cloneV(v.Elem()))
		return r
	case reflect.Struct:
		r := reflect.New(v.Type()).Elem()
		for i := 0; i < v.NumField(); i++ {
			r.Field(i).Set(cloneV(v.Field(i)))
		}
		return r
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		r := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			r.Index(i).Set(cloneV(v.Index(i)))
		}
		return r
	}
	return v
}

var exprT = reflect.TypeOf((*ast.Expr)(nil)).Elem()

// mapExprs replaces each expression in n (post-order) with f(expr).
func mapExprs(n any, f func(ast.Expr) ast.Expr) { mapV(reflect.ValueOf(n), f) }

func mapV(v reflect.Value, f func(ast.Expr) ast.Expr) {
	switch v.Kind() {
	case reflect.Ptr:
		if !v.IsNil() {
			mapV(v.Elem(), f)
		}
	case reflect.Interface:
		if v.IsNil() {
			return
		}
		mapV(v.Elem(), f)
		if v.Type() == exprT && v.CanSet() {
			v.Set(reflect.ValueOf(f(v.Interface().(ast.Expr))))
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			mapV(v.Field(i), f)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			mapV(v.Index(i), f)
		}
	}
}

func rexpr(e ast.Expr, f func(ast.Expr) ast.Expr) ast.Expr {
	box := &ast.ParenExpr{X: e}
	mapExprs(box, f)
	return box.X
}

func subst(n any, m map[string]ast.Expr) {
	mapExprs(n, func(e ast.Expr) ast.Expr {
		if id, ok := e.(*ast.Ident); ok {
			if r, ok := m[id.Name]; ok {
				return clone(r)
			}
		}
		return e
	})
}

func X(s string) ast.Expr {
	e, err := parser.ParseExpr(s)
	if err != nil {
		bad("internal expr %q: %v", s, err)
	}
	return e
}

func SS(s string) []ast.Stmt {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package x\nfunc f() {\n"+s+"\n}", parser.SkipObjectResolution)
	if err != nil {
		bad("internal stmt %q: %v", s, err)
	}
	return f.Decls[0].(*ast.FuncDecl).Body.List
}

func G(format string, a ...any) string {
	return "GHOST_(" + strconv.Quote(fmt.Sprintf(format, a...)) + ")"
}

var ghostRe = regexp.MustCompile(`GHOST_\(("(?:[^"\\]|\\.)*")\)`)

func unghost(s string) string {
	s = ghostRe.ReplaceAllStringFunc(s, func(m string) string {
		q, _ := strconv.Unquote(ghostRe.FindStringSubmatch(m)[1])
		return q
	})
	return strings.ReplaceAll(s, "PERM_", "perm(1/2)")
}

func isIdent(e ast.Expr, n string) bool { id, ok := e.(*ast.Ident); return ok && id.Name == n }

func strLit(e ast.Expr) (string, bool) {
	if b, ok := e.(*ast.BasicLit); ok && b.Kind == token.STRING {
		s, err := strconv.Unquote(b.Value)
		return s, err == nil
	}
	return "", false
}

// ---- translator

type tr struct {
	exprRule func(ast.Expr) ast.Expr           // unit specific, after the common rules
	stmtRule func(ast.Stmt) ([]ast.Stmt, bool) // unit specific
	inline   map[string]*ast.FuncLit           // closures and helpers to inline
	results  []string
	defers   []ast.Stmt // statements to run at exit; flag deferK_ guards number K
	unroll   int
	n        int
	depth    int
	loops    []*loopCtx
	guard    string // receiver whose fields are guarded by status
	maps     map[string]bool
}

type loopCtx struct {
	brk, cnt string
	label    bool
}

func (t *tr) id(p string) string { t.n++; return fmt.Sprintf("%s_%d", p, t.n) }

var known = map[string]bool{}

func init() {
	for _, s := range strings.Fields(`len int int32 int64 uint16 string append make new mkErr sprintfLast anyStr toLower hasSuffix
		joinPath statErr mtime nowT GHOST_ ctxErr semaAcquire procRun nondetErr nondet pickStr parseNamed cap uint64`) {
		known[s] = true
	}
}

var pkgStrip = map[string]bool{"types": true, "phase": true, "hook": true, "envvar": true}

func (t *tr) common(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok {
			full := x.Name + "." + e.Sel.Name
			switch full {
			case "time.Duration", "time.Time":
				return X("int")
			case "time.Second":
				return X("1000000000")
			case "time.Millisecond":
				return X("1000000")
			case "time.Minute":
				return X("60000000000")
			case "metav1.Duration":
				return X("MetaDuration")
			}
			if pkgStrip[x.Name] && ast.IsExported(e.Sel.Name) {
				return e.Sel
			}
		}
	case *ast.Ident:
		if e.Name == "TaskType" {
			return X("string")
		}
	case *ast.CompositeLit:
		if isIdent(e.Type, "int") && len(e.Elts) == 0 {
			return X("0")
		}
	case *ast.CallExpr:
		switch f := show(e.Fun); f {
		case "fmt.Errorf", "errors.New":
			return X("mkErr()")
		case "fmt.Sprintf", "fmt.Sprint":
			if len(e.Args) > 1 {
				if s, ok := strLit(e.Args[0]); ok && strings.HasSuffix(s, "%s") {
					return &ast.CallExpr{Fun: X("sprintfLast"), Args: e.Args[len(e.Args)-1:]}
				}
			}
			return X("anyStr()")
		case "strings.ToLower":
			e.Fun = X("toLower")
		case "strings.HasSuffix":
			e.Fun = X("hasSuffix")
		case "filepath.Join":
			e.Fun = X("joinPath")
		case "time.Now":
			return X("nowT()")
		case "append":
			if !isIdent(e.Args[0], "PERM_") {
				e.Args = append([]ast.Expr{ast.NewIdent("PERM_")}, e.Args...)
			}
		}
	}
	return e
}

func (t *tr) expr(e ast.Expr) ast.Expr {
	if e == nil {
		return nil
	}
	e = rexpr(e, t.common)
	if t.exprRule != nil {
		e = rexpr(e, t.exprRule)
	}
	e = rexpr(e, t.inlineExpr)
	return e
}

// inlineExpr replaces a call of a helper "return expr" by its body.
func (t *tr) inlineExpr(e ast.Expr) ast.Expr {
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return e
	}
	if id, ok := c.Fun.(*ast.Ident); ok {
		if fl := t.inline[id.Name]; fl != nil && len(fl.Body.List) == 1 {
			if r, ok := fl.Body.List[0].(*ast.ReturnStmt); ok && len(r.Results) == 1 {
				t.depth++
				if t.depth > 20 {
					bad("recursive helper %s", id.Name)
				}
				x := clone(r.Results[0])
				m := map[string]ast.Expr{}
				for i, p := range paramNames(fl.Type) {
					m[p] = c.Args[i]
				}
				subst(&ast.ParenExpr{X: x}, m)
				box := &ast.ParenExpr{X: x}
				subst(box, m)
				r := t.expr(box)
				t.depth--
				return r
			}
		}
	}
	return e
}

func paramNames(ft *ast.FuncType) []string {
	var r []string
	if ft.Params != nil {
		for _, f := range ft.Params.List {
			for _, n := range f.Names {
				r = append(r, n.Name)
			}
		}
	}
	return r
}

func (t *tr) checkCalls(n ast.Node) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			switch f := n.Fun.(type) {
			case *ast.Ident:
				if !known[f.Name] {
					bad("call of %s, which has no contract", f.Name)
				}
			case *ast.SelectorExpr:
				if !known["."+f.Sel.Name] {
					bad("call of %s, which has no contract", show(f))
				}
			case *ast.ArrayType, *ast.ParenExpr:
			default:
				bad("call of %T", f)
			}
		case *ast.FuncLit:
			bad("function literal")
		case *ast.TypeAssertExpr:
			bad("type assertion")
		}
		return true
	})
}

func (t *tr) list(in []ast.Stmt) []ast.Stmt {
	var out []ast.Stmt
	for i, s := range in {
		out = append(out, t.stmt(s)...)
		if len(t.loops) > 0 && i < len(in)-1 && mayJump(s) {
			l := t.loops[len(t.loops)-1]
			rest := t.list(in[i+1:])
			return append(out, &ast.IfStmt{Cond: X("!" + l.brk + " && !" + l.cnt), Body: &ast.BlockStmt{List: rest}})
		}
	}
	return out
}

func mayJump(s ast.Stmt) bool {
	r := false
	ast.Inspect(s, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.ForStmt, *ast.RangeStmt, *ast.FuncLit:
			return false
		case *ast.BranchStmt:
			r = true
		}
		return true
	})
	return r
}

func (t *tr) block(b *ast.BlockStmt) *ast.BlockStmt {
	return &ast.BlockStmt{List: t.list(b.List)}
}

func (t *tr) exits() []ast.Stmt {
	var out []ast.Stmt
	for i := len(t.defers) - 1; i >= 0; i-- {
		out = append(out, &ast.IfStmt{Cond: X(fmt.Sprintf("defer%d_", i)), Body: &ast.BlockStmt{List: clone(t.defers[i]).(*ast.BlockStmt).List}})
	}
	return out
}

func (t *tr) guards(n ast.Node, lhs []ast.Expr) []ast.Stmt {
	if t.guard == "" || n == nil {
		return nil
	}
	isG := func(e ast.Node) bool {
		s, ok := e.(*ast.SelectorExpr)
		return ok && isIdent(s.X, t.guard) && (s.Sel.Name == "Phase" || s.Sel.Name == "Message" || s.Sel.Name == "gen" || s.Sel.Name == "cancel")
	}
	for _, l := range lhs {
		if isG(l) {
			return SS(G("assert %s.status.w", t.guard))
		}
	}
	r := false
	ast.Inspect(n, func(n ast.Node) bool { r = r || (n != nil && isG(n)); return true })
	if r {
		return SS(G("assert %s.status.w || %s.status.r > 0", t.guard, t.guard))
	}
	return nil
}

func (t *tr) inlineCall(name string, args []ast.Expr) []ast.Stmt {
	fl := t.inline[name]
	t.depth++
	if t.depth > 20 {
		bad("recursive helper %s", name)
	}
	defer func() { t.depth-- }()
	body := clone(fl.Body)
	ast.Inspect(body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt, *ast.DeferStmt:
			bad("helper %s has a return or a defer", name)
		}
		return true
	})
	m := map[string]ast.Expr{}
	for i, p := range paramNames(fl.Type) {
		if i >= len(args) {
			bad("arguments of %s", name)
		}
		m[p] = args[i]
	}
	subst(body, m)
	save := t.loops
	t.loops = nil
	r := t.block(body)
	t.loops = save
	return []ast.Stmt{r}
}

func (t *tr) stmt(s ast.Stmt) []ast.Stmt {
	if t.stmtRule != nil {
		if r, ok := t.stmtRule(s); ok {
			return r
		}
	}
	one := func(s ast.Stmt) []ast.Stmt { t.checkCalls(s); return []ast.Stmt{s} }
	switch s := s.(type) {
	case *ast.ExprStmt:
		c, ok := s.X.(*ast.CallExpr)
		if !ok {
			bad("expression statement")
		}
		f := show(c.Fun)
		for _, p := range []string{"logger.", "log.", "setTerminalTitle", "ringTerminalBell", "fmt.Print", "fmt.Fprint"} {
			if strings.HasPrefix(f, p) {
				return nil
			}
		}
		if t.guard != "" {
			g := t.guard + ".status"
			switch f {
			case g + ".Lock":
				return SS(G("assert !%s.w && %s.r == 0", g, g) + "\n" + g + ".w = true")
			case g + ".Unlock":
				return SS(G("assert %s.w", g) + "\n" + g + ".w = false")
			case g + ".RLock":
				return SS(G("assert !%s.w", g) + "\n" + g + ".r++")
			case g + ".RUnlock":
				return SS(G("assert %s.r > 0", g) + "\n" + g + ".r--")
			}
		}
		if id, ok := c.Fun.(*ast.Ident); ok && t.inline[id.Name] != nil {
			return t.inlineCall(id.Name, c.Args)
		}
		g := t.guards(s, nil)
		s.X = t.expr(s.X)
		return append(g, one(s)...)
	case *ast.AssignStmt:
		if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
			if fl, ok := s.Rhs[0].(*ast.FuncLit); ok {
				if id, ok := s.Lhs[0].(*ast.Ident); ok && s.Tok == token.DEFINE {
					t.inline[id.Name] = fl
					return nil
				}
			}
		}
		g := t.guards(s, s.Lhs)
		for i := range s.Rhs {
			s.Rhs[i] = t.expr(s.Rhs[i])
		}
		for i := range s.Lhs {
			s.Lhs[i] = t.expr(s.Lhs[i])
		}
		return append(g, one(s)...)
	case *ast.IncDecStmt:
		g := t.guards(s, []ast.Expr{s.X})
		s.X = t.expr(s.X)
		return append(g, one(s)...)
	case *ast.DeclStmt:
		gd := s.Decl.(*ast.GenDecl)
		if gd.Tok == token.TYPE {
			bad("local type")
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			if gd.Tok == token.CONST && (len(vs.Values) != len(vs.Names) || strings.Contains(show(vs), "iota")) {
				bad("local constant")
			}
			vs.Type = t.expr(vs.Type)
			for i := range vs.Values {
				vs.Values[i] = t.expr(vs.Values[i])
			}
		}
		if gd.Tok == token.CONST { // Gobra crashes on local constants
			gd.Tok = token.VAR
		}
		return one(s)
	case *ast.BlockStmt:
		return []ast.Stmt{t.block(s)}
	case *ast.IfStmt:
		var out []ast.Stmt
		if s.Init != nil {
			out = append(out, t.stmt(s.Init)...)
		}
		out = append(out, t.guards(s.Cond, nil)...)
		n := &ast.IfStmt{Cond: t.expr(s.Cond), Body: t.block(s.Body)}
		t.checkCalls(n.Cond)
		if s.Else != nil {
			n.Else = &ast.BlockStmt{List: t.stmt(s.Else)}
		}
		out = append(out, n)
		if s.Init != nil {
			return []ast.Stmt{&ast.BlockStmt{List: out}}
		}
		return out
	case *ast.SwitchStmt:
		var out []ast.Stmt
		if s.Init != nil {
			out = append(out, t.stmt(s.Init)...)
		}
		out = append(out, t.guards(s.Tag, nil)...)
		// a switch becomes an if chain
		tag := ""
		if s.Tag != nil {
			tag = t.id("tag")
			tagE := t.expr(s.Tag)
			t.checkCalls(tagE)
			out = append(out, &ast.AssignStmt{Lhs: []ast.Expr{X(tag)}, Tok: token.DEFINE, Rhs: []ast.Expr{tagE}})
		}
		var def []ast.Stmt
		hasDef := false
		var first, last *ast.IfStmt
		for _, c := range s.Body.List {
			cc := c.(*ast.CaseClause)
			for _, b := range cc.Body {
				if br, ok := b.(*ast.BranchStmt); ok && br.Tok != token.CONTINUE {
					bad("break or fallthrough in switch")
				}
				if mayJump(b) {
					ast.Inspect(b, func(n ast.Node) bool {
						if br, ok := n.(*ast.BranchStmt); ok && br.Tok != token.CONTINUE {
							bad("break in switch")
						}
						return true
					})
				}
			}
			body := t.list(cc.Body)
			if cc.List == nil {
				def, hasDef = body, true
				continue
			}
			var cond ast.Expr
			for _, e := range cc.List {
				e = t.expr(e)
				if tag != "" {
					e = &ast.BinaryExpr{X: X(tag), Op: token.EQL, Y: e}
				}
				if cond == nil {
					cond = e
				} else {
					cond = &ast.BinaryExpr{X: cond, Op: token.LOR, Y: e}
				}
			}
			t.checkCalls(cond)
			n := &ast.IfStmt{Cond: cond, Body: &ast.BlockStmt{List: body}}
			if first == nil {
				first = n
			} else {
				last.Else = n
			}
			last = n
		}
		if first == nil {
			out = append(out, def...)
		} else {
			if hasDef {
				last.Else = &ast.BlockStmt{List: def}
			}
			out = append(out, first)
		}
		return []ast.Stmt{&ast.BlockStmt{List: out}}
	case *ast.ReturnStmt:
		g := t.guards(s, nil)
		var out []ast.Stmt
		out = append(out, g...)
		if len(s.Results) > 0 {
			if len(s.Results) != len(t.results) {
				bad("return arity")
			}
			a := &ast.AssignStmt{Tok: token.ASSIGN}
			for i, r := range s.Results {
				a.Lhs = append(a.Lhs, X(t.results[i]))
				a.Rhs = append(a.Rhs, t.expr(r))
			}
			out = append(out, one(a)...)
		}
		out = append(out, t.exits()...)
		return append(out, &ast.ReturnStmt{})
	case *ast.DeferStmt:
		if len(t.loops) > 0 {
			bad("defer in loop")
		}
		var body []ast.Stmt
		if fl, ok := s.Call.Fun.(*ast.FuncLit); ok {
			body = t.list(fl.Body.List)
		} else {
			body = t.stmt(&ast.ExprStmt{X: s.Call})
		}
		k := len(t.defers)
		t.defers = append(t.defers, &ast.BlockStmt{List: body})
		return SS(fmt.Sprintf("defer%d_ = true", k))
	case *ast.BranchStmt:
		if s.Label != nil || len(t.loops) == 0 {
			bad("branch %s", show(s))
		}
		l := t.loops[len(t.loops)-1]
		switch s.Tok {
		case token.BREAK:
			return SS(l.brk + " = true")
		case token.CONTINUE:
			return SS(l.cnt + " = true")
		}
		bad("branch %s", show(s))
	case *ast.ForStmt:
		return t.forLoop(s)
	case *ast.RangeStmt:
		return t.rangeLoop(s)
	case *ast.EmptyStmt:
		return nil
	}
	bad("statement %T", s)
	return nil
}

// unrollLoop makes K copies of a loop body; paths with more iterations are cut
// (bounded checking), so no loop invariant depends on how the loop is written.
func (t *tr) unrollLoop(k int, iter func(j int) (pre []ast.Stmt, cond string, bind []ast.Stmt), body *ast.BlockStmt, post func() []ast.Stmt) []ast.Stmt {
	if k == 0 {
		bad("loop without a bound")
	}
	brk := t.id("brk")
	var build func(j int) []ast.Stmt
	build = func(j int) []ast.Stmt {
		pre, cond, bind := iter(j)
		if j == k {
			return append(pre, &ast.IfStmt{Cond: X(cond), Body: &ast.BlockStmt{List: SS(G("assume false"))}})
		}
		cnt := t.id("cnt")
		in := SS(cnt + " := false\n" + cnt + " = " + cnt)
		in = append(in, bind...)
		t.loops = append(t.loops, &loopCtx{brk: brk, cnt: cnt})
		in = append(in, &ast.BlockStmt{List: t.list(clone(body).List)})
		t.loops = t.loops[:len(t.loops)-1]
		var next []ast.Stmt
		if post != nil {
			next = append(next, post()...)
		}
		next = append(next, build(j+1)...)
		in = append(in, &ast.IfStmt{Cond: X("!" + brk), Body: &ast.BlockStmt{List: next}})
		return append(pre, &ast.IfStmt{Cond: X(cond), Body: &ast.BlockStmt{List: in}})
	}
	out := SS(brk + " := false\n" + brk + " = " + brk)
	return append(out, build(0)...)
}

func (t *tr) forLoop(s *ast.ForStmt) []ast.Stmt {
	var out []ast.Stmt
	if s.Init != nil {
		out = append(out, t.stmt(s.Init)...)
	}
	cond := "true"
	if s.Cond != nil {
		c := t.expr(clone(s.Cond))
		t.checkCalls(c)
		cond = show(c)
	}
	out = append(out, t.unrollLoop(t.unroll, func(int) ([]ast.Stmt, string, []ast.Stmt) { return nil, cond, nil }, s.Body, func() []ast.Stmt {
		if s.Post == nil {
			return nil
		}
		return t.stmt(clone(s.Post))
	})...)
	return []ast.Stmt{&ast.BlockStmt{List: out}}
}

func named(e ast.Expr) string {
	if e == nil || isIdent(e, "_") {
		return ""
	}
	return show(e)
}

func (t *tr) rangeLoop(s *ast.RangeStmt) []ast.Stmt {
	key, val := named(s.Key), named(s.Value)
	if s.Tok == token.ASSIGN {
		bad("range with =")
	}
	x := show(t.expr(s.X))
	use := func(v string) string { return v + " = " + v }
	if t.maps[x] || t.maps["*"] {
		seen, tmp := t.id("seen"), t.id("m")
		out := SS(tmp + " := " + x + "\n" + G("ghost var %s set[string] = set[string]{}", seen))
		ks := make([]string, t.unroll+1)
		return []ast.Stmt{&ast.BlockStmt{List: append(out, t.unrollLoop(t.unroll, func(j int) ([]ast.Stmt, string, []ast.Stmt) {
			ks[j] = t.id("k")
			ok := t.id("ok")
			pre := SS(fmt.Sprintf("%s, %s := pickStr(%s, %s)", ks[j], ok, tmp, seen))
			src := G("ghost %s = %s union set[string]{%s}", seen, seen, ks[j])
			if key != "" {
				src += "\n" + key + " := " + ks[j] + "\n" + use(key)
			}
			if val != "" {
				src += "\n" + val + " := " + tmp + "[" + ks[j] + "]\n" + use(val)
			}
			return pre, ok, SS(src)
		}, s.Body, nil)...)}}
	}
	tmp := t.id("s")
	out := SS(tmp + " := " + x)
	return []ast.Stmt{&ast.BlockStmt{List: append(out, t.unrollLoop(t.unroll, func(j int) ([]ast.Stmt, string, []ast.Stmt) {
		src := ""
		if key != "" {
			src += fmt.Sprintf("%s := %d\n%s\n", key, j, use(key))
		}
		if val != "" {
			src += fmt.Sprintf("%s := %s[%d]\n%s\n", val, tmp, j, use(val))
		}
		return nil, fmt.Sprintf("%d < len(%s)", j, tmp), SS(src)
	}, s.Body, nil)...)}}
}

// ---- one function

type spec struct {
	contract string // $r receiver, $1.. parameters, #1.. results
	unroll   int
	guard    bool
	maps     string
	exprRule func(ast.Expr) ast.Expr
	stmtRule func(ast.Stmt) ([]ast.Stmt, bool)
	prep     func(*ast.FuncDecl)
}

func fill(c, recv string, ps, rs []string) string {
	c = strings.ReplaceAll(c, "$r", recv)
	for i, p := range ps {
		c = strings.ReplaceAll(c, fmt.Sprintf("$%d", i+1), p)
	}
	for i, p := range rs {
		c = strings.ReplaceAll(c, fmt.Sprintf("#%d", i+1), p)
	}
	return c
}

func genFunc(p *pkg, name string, sp *spec) (string, error) {
	var out string
	err := try(func() {
		d := p.funcs[name]
		if d == nil {
			bad("function %s not found", name)
		}
		d = clone(d)
		if sp.prep != nil {
			sp.prep(d)
		}
		t := &tr{exprRule: sp.exprRule, stmtRule: sp.stmtRule, inline: helpers(p), unroll: sp.unroll, maps: map[string]bool{}}
		recv := ""
		if d.Recv != nil {
			f := d.Recv.List[0]
			if len(f.Names) == 0 {
				f.Names = []*ast.Ident{ast.NewIdent("recv_")}
			}
			recv = f.Names[0].Name
			f.Type = t.expr(f.Type)
		}
		if sp.guard {
			t.guard = recv
		}
		for _, m := range strings.Fields(sp.maps) {
			t.maps[m] = true
		}
		pn := 0
		if d.Type.Params != nil {
			for _, f := range d.Type.Params.List {
				f.Type = t.expr(f.Type)
				for i := range f.Names {
					if f.Names[i].Name == "_" {
						f.Names[i] = ast.NewIdent(fmt.Sprintf("p%d_", pn))
					}
					pn++
				}
			}
		}
		if d.Type.Results != nil {
			n := 0
			for _, f := range d.Type.Results.List {
				f.Type = t.expr(f.Type)
				if len(f.Names) == 0 {
					n++
					f.Names = []*ast.Ident{ast.NewIdent(fmt.Sprintf("res%d_", n))}
				}
				for _, id := range f.Names {
					t.results = append(t.results, id.Name)
				}
			}
		}
		body := t.block(d.Body)
		if len(t.results) == 0 {
			body.List = append(body.List, t.exits()...)
		}
		var pre []ast.Stmt
		for i := range t.defers {
			pre = append(pre, SS(fmt.Sprintf("defer%d_ := false", i))...)
		}
		d.Body = &ast.BlockStmt{List: append(pre, body.List...)}
		d.Doc = nil
		out = fill(strings.TrimSpace(sp.contract), recv, paramNames(d.Type), t.results) + "\n" + unghost(show(d)) + "\n"
	})
	return out, err
}

// helpers lists the functions of p that have no contract: calls are inlined.
func helpers(p *pkg) map[string]*ast.FuncLit {
	m := map[string]*ast.FuncLit{}
	for n, d := range p.funcs {
		if d.Recv == nil && !known[n] && d.Body != nil && d.Type.TypeParams == nil {
			m[n] = &ast.FuncLit{Type: d.Type, Body: d.Body}
		}
	}
	return m
}

func try(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if u, ok := r.(unsupported); ok {
				err = fmt.Errorf("%s", u.msg)
				return
			}
			err = fmt.Errorf("translator: %v", r)
		}
	}()
	f()
	return nil
}
