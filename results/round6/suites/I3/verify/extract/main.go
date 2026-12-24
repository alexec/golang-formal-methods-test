// Command extract prepares the Go code of ../internal for go2lean v0.36.0.
//
// It reads the current source on each run and writes package "core": the
// declarations of internal/*.go and the pieces of RunSubgraph, rewritten into the
// subset that go2lean translates. The rewrites are mechanical (see REPORT.md).
// It has no copy of the code: a piece that it cannot find is an error (exit 2).
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func die(f string, a ...any) { fmt.Fprintf(os.Stderr, "extract: "+f+"\n", a...); os.Exit(2) }

type imp struct {
	std  types.Importer
	fset *token.FileSet
	root string
	got  map[string]*types.Package
}

var realStd = map[string]bool{"fmt": true, "strings": true, "sync": true, "time": true, "context": true, "errors": true, "bytes": true, "strconv": true, "io": true, "os": true, "log": true, "maps": true, "slices": true, "sort": true}

func (m *imp) Import(p string) (*types.Package, error) {
	if q := m.got[p]; q != nil {
		return q, nil
	}
	var q *types.Package
	const mod = "github.com/kitproj/kit/"
	if realStd[p] {
		var err error
		if q, err = m.std.Import(p); err != nil {
			return nil, err
		}
	} else if strings.HasPrefix(p, mod) && !strings.HasSuffix(p, "/proc") {
		files := parseDir(m.fset, filepath.Join(m.root, strings.TrimPrefix(p, mod)))
		c := types.Config{Importer: m, Error: func(error) {}}
		q, _ = c.Check(p, m.fset, files, nil)
	} else {
		q = types.NewPackage(p, filepath.Base(p))
		q.MarkComplete()
	}
	m.got[p] = q
	return q, nil
}

func parseDir(fset *token.FileSet, dir string) []*ast.File {
	var fs []*ast.File
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	sort.Strings(names)
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			die("%v", err)
		}
		fs = append(fs, f)
	}
	if len(fs) == 0 {
		die("no Go files in %s", dir)
	}
	return fs
}

var (
	fset = token.NewFileSet()
	info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	out  bytes.Buffer
	seq  int
)

func src(n any) string {
	if n == nil {
		return ""
	}
	var b bytes.Buffer
	if err := format.Node(&b, token.NewFileSet(), n); err != nil {
		die("print: %v", err)
	}
	return b.String()
}

// tr is one translation of one region of code to text.
type tr struct {
	node    string                  // the type for the parameter Node of DAG: "bool" or "TaskNode"
	env     map[types.Object]string // variables that live in the environment
	lift    map[types.Object]bool   // function literals that became functions
	liftN   map[types.Object]string
	defers  []string
	inBody  bool // a body with defers
	strip   bool // remove the locks of TaskNode and logWriter
	results bool
}

func obj(e ast.Expr) types.Object {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		if o := info.Uses[id]; o != nil {
			return o
		}
		return info.Defs[id]
	}
	return nil
}

func typeOf(e ast.Expr) types.Type {
	if t := info.TypeOf(e); t != nil {
		return t
	}
	return types.Typ[types.Invalid]
}

// cmap gives the name of the struct that stands for a map whose values are
// slices, maps, pointers or structs that hold them, or "".
func (t *tr) cmap(ty types.Type) string {
	if ty == nil {
		return ""
	}
	if p, ok := ty.Underlying().(*types.Pointer); ok {
		ty = p.Elem()
	}
	m, ok := ty.Underlying().(*types.Map)
	if !ok {
		return ""
	}
	if n, ok := ty.(*types.Named); ok && n.Obj().Name() == "dispatches" {
		return "dispatches"
	}
	if _, ok := m.Elem().(*types.TypeParam); ok {
		if t.node == "TaskNode" {
			return "NM"
		}
		return ""
	}
	switch e := m.Elem().Underlying().(type) {
	case *types.Slice:
		return "SM"
	case *types.Map:
		return "dispatches"
	case *types.Pointer:
		if strings.HasSuffix(e.Elem().String(), ".TaskNode") {
			return "NM"
		}
	case *types.Struct:
		if strings.HasSuffix(m.Elem().String(), "types.Task") {
			return "TM"
		}
	}
	return ""
}

func (t *tr) typ(e ast.Expr) string {
	if c := t.cmap(typeOf(e)); c != "" {
		return c
	}
	switch x := e.(type) {
	case *ast.Ident:
		if x.Name == "Node" {
			return t.node
		}
	case *ast.StarExpr:
		return "*" + t.typ(x.X)
	case *ast.ArrayType:
		return "[" + t.expr(x.Len) + "]" + t.typ(x.Elt)
	case *ast.MapType:
		return "map[" + t.typ(x.Key) + "]" + t.typ(x.Value)
	case *ast.Ellipsis:
		return "..." + t.typ(x.Elt)
	case *ast.IndexExpr:
		return t.dag(src(x.X), src(x.Index))
	}
	return src(e)
}

func (t *tr) dag(name, arg string) string {
	if arg == "*TaskNode" || arg == "Node" && t.node == "TaskNode" {
		return name + "N"
	}
	return name
}

func (t *tr) exprs(es []ast.Expr) string {
	var s []string
	for _, e := range es {
		s = append(s, t.expr(e))
	}
	return strings.Join(s, ", ")
}

func isSlice(ty types.Type) bool { _, ok := ty.Underlying().(*types.Slice); return ok }

func (t *tr) expr(e ast.Expr) string {
	switch x := e.(type) {
	case nil:
		return ""
	case *ast.Ident:
		if o := obj(x); o != nil {
			if n, ok := t.env[o]; ok {
				return n
			}
		}
		if x.Name == "poisonPill" {
			return `"poison"`
		}
		return x.Name
	case *ast.BasicLit:
		return x.Value
	case *ast.ParenExpr:
		return "(" + t.expr(x.X) + ")"
	case *ast.SelectorExpr:
		if s := info.Selections[x]; s != nil && len(s.Index()) == 2 && s.Kind() == types.FieldVal {
			return t.expr(x.X) + ".Task." + x.Sel.Name // a field of the embedded Task
		}
		return t.expr(x.X) + "." + x.Sel.Name
	case *ast.StarExpr:
		return "*" + t.expr(x.X)
	case *ast.UnaryExpr:
		if x.Op == token.AND && strings.HasSuffix(typeOf(x.X).String(), ".TaskNode") {
			return t.expr(x.X)
		}
		return x.Op.String() + t.expr(x.X)
	case *ast.BinaryExpr:
		l, r := t.expr(x.X), t.expr(x.Y)
		if r == "nil" && isSlice(typeOf(x.X)) {
			return map[string]string{"==": "len(" + l + ") == 0", "!=": "len(" + l + ") > 0"}[x.Op.String()]
		}
		if _, ok := x.X.(*ast.Ident); ok && r == "nil" && strings.HasSuffix(typeOf(x.X).String(), "types.Probe") {
			return map[string]string{"!=": l, "==": "!" + l}[x.Op.String()]
		}
		if r == "nil" && l == "ze.ctxErr()" {
			return map[string]string{"!=": "ze.cancelled", "==": "!ze.cancelled"}[x.Op.String()]
		}
		return l + " " + x.Op.String() + " " + r
	case *ast.IndexExpr:
		if t.cmap(typeOf(x.X)) != "" {
			return t.expr(x.X) + ".get(" + t.expr(x.Index) + ")"
		}
		if tv := info.Types[x.Index]; tv.IsType() {
			return t.dag(src(x.X), src(x.Index))
		}
		return t.expr(x.X) + "[" + t.expr(x.Index) + "]"
	case *ast.SliceExpr:
		return t.expr(x.X) + "[" + t.expr(x.Low) + ":" + t.expr(x.High) + "]"
	case *ast.TypeAssertExpr:
		return t.expr(x.X) + ".(" + t.typ(x.Type) + ")"
	case *ast.CompositeLit:
		if c := t.cmap(typeOf(x)); c != "" {
			if len(x.Elts) > 0 {
				die("%s: a map literal with elements", fset.Position(x.Pos()))
			}
			return c + "{}"
		}
		var s []string
		for _, el := range x.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				if strings.HasSuffix(typeOf(x).String(), ".TaskNode") {
					if k := src(kv.Key); k == "cancel" || k == "mu" || k == "status" {
						continue
					}
				}
				s = append(s, src(kv.Key)+": "+t.expr(kv.Value))
			} else {
				s = append(s, t.expr(el))
			}
		}
		return t.typ(x.Type) + "{" + strings.Join(s, ", ") + "}"
	case *ast.CallExpr:
		return t.call(x)
	case *ast.ArrayType, *ast.MapType:
		return t.typ(x)
	}
	die("%s: an expression %T that the extractor does not know: %s", fset.Position(e.Pos()), e, src(e))
	return ""
}

func (t *tr) call(x *ast.CallExpr) string {
	f := src(x.Fun)
	last := f[strings.LastIndex(f, ".")+1:]
	if o := obj(x.Fun); o != nil {
		if n, ok := t.liftN[o]; ok {
			var s []string
			for _, a := range x.Args {
				if !isNode(typeOf(a)) {
					s = append(s, t.expr(a))
				}
			}
			return n + "(" + strings.Join(append([]string{"ze"}, s...), ", ") + ")"
		}
	}
	switch f {
	case "make":
		if c := t.cmap(typeOf(x.Args[0])); c != "" {
			return c + "{}"
		}
		if _, ok := typeOf(x.Args[0]).Underlying().(*types.Map); ok {
			return "make(" + t.typ(x.Args[0]) + ")"
		}
	case "len":
		if t.cmap(typeOf(x.Args[0])) != "" {
			return t.expr(x.Args[0]) + ".size()"
		}
	case "append":
		return "catS(" + t.exprs(x.Args) + map[bool]string{true: "..."}[x.Ellipsis.IsValid()] + ")"
	case "filepath.Abs":
		return "zzAbs(" + t.exprs(x.Args) + ")"
	case "exec.CommandContext":
		return "zzCmd(" + t.exprs(x.Args[1:]) + "...)"
	case "os.Environ":
		return "zzOsEnv()"
	case "cmd.Start":
		return "ze.start(cmd)"
	case "cmd.Wait":
		return "ze.wait()"
	case "os.FindProcess":
		return "ze.find(" + t.exprs(x.Args) + ")"
	case "target.Signal":
		return `ze.signal("` + src(x.Args[0]) + `")`
	case "ignoreProcessFinishedErr":
		return t.expr(x.Args[0])
	case "h.spec.GetTerminationGracePeriod":
		return "h.zzGrace()"
	case "h.GetCommand", "t.GetCommand":
		return "tp(" + map[string]string{"h": "h.Task", "t": "t"}[f[:1]] + ").GetCommand()"
	case "ctx.Err":
		return "ze.ctxErr()"
	case "errors.Is":
		if src(x.Args[0]) == "ctx.Err()" {
			return "ze.cancelled"
		}
	case "cancel":
		return `ze.ev("cancel")`
	case "sema.Acquire":
		return "ze.acquire(" + t.expr(x.Args[1]) + ")"
	case "p.Run":
		return "ze.run()"
	case "t.Skip":
		return "ze.skip"
	case "time.Sleep":
		return "ze.sleep(" + t.exprs(x.Args) + ")"
	case "http.Get":
		return "ze.httpGet(" + t.exprs(x.Args) + ")"
	case "net.Dial":
		return "ze.dial(" + t.exprs(x.Args) + ")"
	case "callback":
		return "ze.callback(" + t.expr(x.Args[0]) + ")"
	case "sendStatus":
		return "z_sendStatus(ze)"
	case "file.Write":
		return "ze.fileWrite(" + t.exprs(x.Args) + ")"
	case "file.Sync":
		return "ze.fileSync()"
	case "os.Create":
		return "ze.create(" + t.exprs(x.Args) + ")"
	case "util.GetMutex", "semaphores.Get":
		return "ze.get(" + t.exprs(x.Args) + ")"
	case "runLifecycleHook":
		return "ze.hook(" + t.expr(x.Args[0]) + ")"
	case "lw.prefixSuffixProvider":
		return "lw.pre, lw.suf"
	case "lw.logger.Printf":
		return "lw.line(fmt.Sprintf(" + t.exprs(x.Args) + "))"
	}
	if last == "Reset" && strings.HasPrefix(f, "stallTimers") {
		return `ze.ev("stall-reset")`
	}
	if f == "fmt.Sprintf" || f == "fmt.Errorf" || f == "fmt.Sprint" {
		var s []string
		for i, a := range x.Args {
			v := t.expr(a)
			if i == 0 {
				v = strings.ReplaceAll(v, "%w", "%v")
			}
			if ty := typeOf(a).String(); ty == "error" {
				v = `"err"`
			} else if ty == "[]string" {
				v = "strings.Join(" + v + `, " ")`
			}
			if strings.HasSuffix(typeOf(a).String(), "time.Duration") {
				v += ".String()"
			}
			s = append(s, v)
		}
		return f + "(" + strings.Join(s, ", ") + ")"
	}
	if fl, ok := x.Fun.(*ast.FuncLit); ok && len(x.Args) == 0 {
		n := fmt.Sprintf("zlit%d", seq)
		seq++
		ps, as := "", ""
		var vs []types.Object
		for v := range captured(fl) {
			if t.env[v] == "" {
				vs = append(vs, v)
			}
		}
		sort.Slice(vs, func(i, j int) bool { return vs[i].Pos() < vs[j].Pos() })
		for _, v := range vs {
			ps += ", " + v.Name() + " " + types.TypeString(v.Type(), func(p *types.Package) string { return p.Name() })
			as += ", " + v.Name()
		}
		t.emitFunc(n, fl, ps)
		return n + "(ze" + as + ")"
	}
	var s []string
	for _, a := range x.Args {
		s = append(s, t.expr(a))
	}
	if sel, ok := x.Fun.(*ast.SelectorExpr); ok && strings.HasSuffix(typeOf(sel.X).String(), "types.Task") {
		return "tp(" + t.expr(sel.X) + ")." + sel.Sel.Name + "(" + strings.Join(s, ", ") + ")"
	}
	return t.expr(x.Fun) + "(" + strings.Join(s, ", ") + map[bool]string{true: "..."}[x.Ellipsis.IsValid()] + ")"
}

func isNode(ty types.Type) bool {
	p, ok := ty.(*types.Pointer)
	return ok && strings.HasSuffix(p.Elem().String(), ".TaskNode")
}

// emitFunc writes a function literal as a function of the environment ze.
func (t *tr) emitFunc(name string, fl *ast.FuncLit, more string) {
	u := *t
	u.defers, u.inBody = nil, false
	var ps []string
	for _, f := range fl.Type.Params.List {
		for _, n := range f.Names {
			o := info.Defs[n]
			if isNode(typeOf(f.Type)) {
				u.env[o] = "ze.node"
				continue
			}
			ps = append(ps, n.Name+" "+t.typ(f.Type))
		}
	}
	body := u.block(fl.Body.List)
	s := "func " + name + "(" + strings.Join(append([]string{"ze *Env"}, ps...), ", ") + more + ")" + t.res(fl.Type) + " {\n" + body + "}\n\n"
	out.WriteString(s)
}

func (t *tr) res(f *ast.FuncType) string {
	if f.Results == nil {
		return ""
	}
	var s []string
	for _, r := range f.Results.List {
		ty := t.typ(r.Type)
		if len(r.Names) == 0 {
			s = append(s, ty)
		}
		for _, n := range r.Names {
			s = append(s, n.Name+" "+ty)
		}
	}
	return " (" + strings.Join(s, ", ") + ")"
}

func (t *tr) block(ss []ast.Stmt) string {
	var b strings.Builder
	for _, s := range ss {
		b.WriteString(t.stmt(s))
		b.WriteString("\n")
	}
	return b.String()
}

func (t *tr) runDefers() string { return "zDefers(ze)\n" }

// logged gives uses of the identifiers in the arguments of a removed logging call.
func (t *tr) logged(c *ast.CallExpr) string {
	s := ""
	for _, a := range c.Args {
		ast.Inspect(a, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				ast.Inspect(sel.X, func(m ast.Node) bool {
					if id, ok := m.(*ast.Ident); ok {
						s += t.use(id)
					}
					return true
				})
				return false
			}
			if id, ok := n.(*ast.Ident); ok {
				s += t.use(id)
			}
			return true
		})
	}
	return s
}

func (t *tr) use(id *ast.Ident) string {
	v, ok := info.Uses[id].(*types.Var)
	if !ok || v.IsField() || v.Parent() == nil || v.Parent() == v.Pkg().Scope() {
		return ""
	}
	if _, ok := t.env[v]; ok {
		return ""
	}
	return "_ = " + id.Name + "\n"
}

var dropCalls = map[string]bool{"setTerminalTitle": true, "ringTerminalBell": true, "wg.Wait": true, "log.Println": true, "log.Printf": true}

func (t *tr) stmt(s ast.Stmt) string {
	switch x := s.(type) {
	case nil, *ast.EmptyStmt:
		return ""
	case *ast.BlockStmt:
		return "{\n" + t.block(x.List) + "}"
	case *ast.ExprStmt:
		c, ok := x.X.(*ast.CallExpr)
		if !ok {
			break
		}
		f := src(c.Fun)
		if sel, ok := c.Fun.(*ast.SelectorExpr); ok && isNode(typeOf(sel.X)) {
			f = "node." + sel.Sel.Name // the name of the variable does not matter
		}
		if strings.HasPrefix(f, "logger.") {
			return t.logged(c)
		}
		if dropCalls[f] {
			return ""
		}
		if t.strip && (strings.HasPrefix(f, "n.status.") || strings.HasPrefix(f, "lw.mu.")) {
			return ""
		}
		switch f {
		case "node.doCancel", "node.setCancel":
			return `ze.ev("` + f[5:] + `:" + ` + t.expr(c.Fun.(*ast.SelectorExpr).X) + `.Name)`
		case "node.mu.Lock", "node.mu.Unlock", "mu.Lock", "mu.Unlock", "wg.Done", "wg.Add", "file.Close", "sema.Release", "close":
			return `ze.ev("` + f + `")`
		case "node.setStatus":
			return "ze.setStatus(" + t.exprs(c.Args) + ")"
		case "node.nextGen":
			return "ze.nextGen()"
		case "panic":
			return `panic("panic")`
		}
		return t.expr(c)
	case *ast.SendStmt:
		if src(x.Chan) == "statusEvents" {
			return `ze.ev("ui")`
		}
		if src(x.Chan) != "events" {
			break
		}
		switch ty := typeOf(x.Value).String(); {
		case strings.HasSuffix(ty, "childEvent"):
			return `ze.send("child:" + string(` + t.expr(x.Value) + `))`
		case ty == "string":
			return `ze.send("run:" + ` + t.expr(x.Value) + `)`
		default:
			return `ze.send(` + t.expr(x.Value) + `)`
		}
	case *ast.DeferStmt:
		if t.strip && (strings.HasPrefix(src(x.Call.Fun), "n.status.") || strings.HasPrefix(src(x.Call.Fun), "lw.mu.")) || src(x.Call.Fun) == "resp.Body.Close" {
			return ""
		}
		if !t.inBody {
			break
		}
		i := len(t.defers)
		var d string
		if fl, ok := x.Call.Fun.(*ast.FuncLit); ok && len(x.Call.Args) == 0 {
			d = t.block(fl.Body.List)
		} else {
			d = t.stmt(&ast.ExprStmt{X: x.Call})
		}
		t.defers = append(t.defers, d)
		return fmt.Sprintf("ze.defers = append(ze.defers, %d)", i)
	case *ast.GoStmt:
		f := src(x.Call.Fun)
		if f == "probeLoop" {
			return `ze.ev("probe:` + src(x.Call.Args[2]) + `")`
		}
		if _, ok := x.Call.Fun.(*ast.FuncLit); ok {
			return `ze.ev("go")`
		}
	case *ast.IncDecStmt:
		return t.expr(x.X) + x.Tok.String()
	case *ast.BranchStmt:
		if x.Label == nil {
			return x.Tok.String()
		}
	case *ast.ReturnStmt:
		d := ""
		if t.inBody {
			d = t.runDefers()
		}
		var r []string
		for _, e := range x.Results {
			v := t.expr(e)
			if _, ok := typeOf(e).Underlying().(*types.Map); ok && strings.HasPrefix(v, "ze.") {
				v = "maps.Clone(" + v + ")"
			}
			r = append(r, v)
		}
		if r != nil || d == "" {
			return d + "return " + strings.Join(r, ", ")
		}
		return "{\n" + d + "return\n}"
	case *ast.IfStmt:
		s := "if "
		if x.Init != nil {
			s += t.stmt(x.Init) + "; "
		}
		s += t.expr(x.Cond) + " {\n" + t.block(x.Body.List) + "}"
		if x.Else != nil {
			s += " else " + t.stmt(x.Else)
		}
		return s
	case *ast.SwitchStmt:
		s := "switch "
		if x.Init != nil {
			s += t.stmt(x.Init) + "; "
		}
		return s + t.expr(x.Tag) + " {\n" + t.block(x.Body.List) + "}"
	case *ast.CaseClause:
		if x.List == nil {
			return "default:\n" + t.block(x.Body)
		}
		return "case " + t.exprs(x.List) + ":\n" + t.block(x.Body)
	case *ast.SelectStmt:
		return t.sel(x)
	case *ast.ForStmt:
		seq++
		f := fmt.Sprintf("zf%d", seq)
		h := "for "
		if x.Init != nil || x.Post != nil {
			h += t.stmt(x.Init) + "; " + t.expr(x.Cond) + "; " + t.stmt(x.Post)
		} else {
			c := t.expr(x.Cond)
			if c == "" {
				c = f + " > 0"
			}
			h += c
		}
		return f + " := 1000\n//lean:decreases " + f + "\n" + h + " {\nif " + f + " <= 0 {\npanic(\"fuel\")\n}\n" + f + "--\n" + t.block(x.Body.List) + "}"
	case *ast.RangeStmt:
		return t.rng(x)
	case *ast.DeclStmt:
		return t.decl(x.Decl.(*ast.GenDecl))
	case *ast.AssignStmt:
		return t.assign(x)
	}
	die("%s: a statement %T that the extractor does not know: %.80s", fset.Position(s.Pos()), s, src(s))
	return ""
}

func (t *tr) sel(x *ast.SelectStmt) string {
	var done, other *ast.CommClause
	for _, c := range x.Body.List {
		cc := c.(*ast.CommClause)
		if cc.Comm != nil && strings.Contains(src(cc.Comm), "<-ctx.Done()") {
			done = cc
		} else if other == nil && (cc.Comm == nil || strings.Contains(src(cc.Comm), "<-time.After(")) {
			other = cc
		} else {
			die("%s: a select case that the extractor does not know", fset.Position(c.Pos()))
		}
	}
	if other == nil {
		die("%s: a select with no known case", fset.Position(x.Pos()))
	}
	w := ""
	if other.Comm != nil {
		c := other.Comm.(*ast.ExprStmt).X.(*ast.UnaryExpr).X.(*ast.CallExpr)
		w = "ze.sleep(" + t.exprs(c.Args) + ")\n"
	}
	if done == nil {
		return w + t.block(other.Body)
	}
	return "if ze.done() {\n" + t.block(done.Body) + "} else {\n" + w + t.block(other.Body) + "}"
}

func (t *tr) rng(x *ast.RangeStmt) string {
	m := t.expr(x.X)
	k, v := "_", "_"
	if x.Key != nil {
		k = src(x.Key)
	}
	if x.Value != nil {
		v = src(x.Value)
	}
	if t.cmap(typeOf(x.X)) != "" {
		seq++
		i := fmt.Sprintf("zi%d", seq)
		s := "for " + i + ", " + k + " := range " + m + ".K {\n"
		if v != "_" {
			s += v + " := " + m + ".V[" + i + "]\n"
		} else {
			s += "_ = " + i + "\n"
		}
		return s + t.block(x.Body.List) + "}"
	}
	h := "for "
	if x.Key != nil {
		h += k
		if x.Value != nil {
			h += ", " + v
		}
		h += " " + x.Tok.String() + " "
	}
	return h + "range " + m + " {\n" + t.block(x.Body.List) + "}"
}

func (t *tr) decl(d *ast.GenDecl) string {
	s := ""
	for _, sp := range d.Specs {
		v, ok := sp.(*ast.ValueSpec)
		if !ok {
			die("%s: a local type", fset.Position(d.Pos()))
		}
		if d.Tok == token.CONST {
			s += "const " + src(v.Names[0]) + " = " + t.exprs(v.Values) + "\n"
			continue
		}
		for i, n := range v.Names {
			o := info.Defs[n]
			if t.lift[o] || n.Name == "out" {
				continue
			}
			if e, ok := t.env[o]; ok {
				if len(v.Values) > 0 {
					s += e + " = " + t.expr(v.Values[i]) + "\n"
				}
				continue
			}
			s += "var " + n.Name
			if v.Type != nil {
				s += " " + t.typ(v.Type)
			}
			if len(v.Values) > 0 {
				s += " = " + t.expr(v.Values[i])
			}
			s += "\n"
		}
	}
	return s
}

var dropDefs = map[string]bool{"out": true, "logger": true, "buf": true, "pwd": true, "events": true, "sema": false}

func (t *tr) assign(x *ast.AssignStmt) string {
	l0 := src(x.Lhs[0])
	if l0 == "events" {
		if c, ok := x.Rhs[0].(*ast.CallExpr); ok && src(c.Fun) == "make" {
			if len(c.Args) == 1 {
				return "ze.capacity = 0"
			}
			return "ze.capacity = " + t.expr(c.Args[1])
		}
	}
	if o := obj(x.Lhs[0]); o != nil && t.lift[o] {
		return ""
	}
	if dropDefs[l0] {
		return ""
	}
	r0 := src(x.Rhs[0])
	switch {
	case strings.HasPrefix(r0, "filepath.Join("), strings.HasPrefix(r0, "filepath.Base("):
		if l0 == "logFile" {
			c := x.Rhs[0].(*ast.CallExpr)
			return l0 + " := " + strings.TrimPrefix(strings.Join([]string{t.expr(c.Args[0]), t.expr(c.Args[len(c.Args)-1])}, ` + "/" + `), "")
		}
		return ""
	case len(x.Rhs) == 1 && typeOf(x.Rhs[0]).String() == "*github.com/kitproj/kit/internal/types.Probe":
		return l0 + " := isP(" + t.expr(x.Rhs[0]) + ")"
	case strings.HasPrefix(r0, "proc.New("):
		return `ze.ev("proc.New")`
	case strings.HasPrefix(r0, "util.GetMutex("), strings.HasPrefix(r0, "semaphores.Get("):
		return t.expr(x.Rhs[0])
	case strings.HasPrefix(r0, "context.WithCancel("):
		return `ze.ev("newctx")`
	case strings.HasPrefix(r0, "os.Create("):
		return "err := " + t.expr(x.Rhs[0])
	case strings.HasPrefix(r0, "io.ReadAll("):
		return `data := ""`
	case strings.HasPrefix(r0, "net.Dial("):
		return src(x.Lhs[len(x.Lhs)-1]) + " " + x.Tok.String() + " " + t.expr(x.Rhs[0])
	}
	// a map with values that share memory: m[k] = v
	if ix, ok := x.Lhs[0].(*ast.IndexExpr); ok && len(x.Lhs) == 1 && x.Tok == token.ASSIGN && t.cmap(typeOf(ix.X)) != "" {
		return t.expr(ix.X) + ".set(" + t.expr(ix.Index) + ", " + t.expr(x.Rhs[0]) + ")"
	}
	var rhs string
	if ix, ok := x.Rhs[0].(*ast.IndexExpr); ok && len(x.Lhs) == 2 && len(x.Rhs) == 1 && t.cmap(typeOf(ix.X)) != "" {
		rhs = t.expr(ix.X) + ".get2(" + t.expr(ix.Index) + ")"
	} else if c, ok := x.Rhs[0].(*ast.CallExpr); ok && src(c.Fun) == "append" && src(c.Args[0]) == l0 && len(x.Lhs) == 1 {
		if _, isIx := x.Lhs[0].(*ast.IndexExpr); !isIx {
			rhs = "append(" + t.exprs(c.Args) + map[bool]string{true: "..."}[c.Ellipsis.IsValid()] + ")"
		}
	}
	if rhs == "" {
		rhs = t.exprs(x.Rhs)
	}
	tok := x.Tok.String()
	var ls []string
	for _, l := range x.Lhs {
		if o := obj(l); o != nil {
			if _, ok := t.env[o]; ok {
				tok = strings.TrimPrefix(tok, ":")
			}
		}
		ls = append(ls, t.expr(l))
	}
	return strings.Join(ls, ", ") + " " + tok + " " + rhs
}

// captured gives the variables of the function fn that the literals use and that
// are declared outside them.
func captured(fl *ast.FuncLit) map[types.Object]bool {
	r := map[types.Object]bool{}
	ast.Inspect(fl.Body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if v, ok := info.Uses[id].(*types.Var); ok && !v.IsField() && v.Pkg() != nil && v.Parent() != nil && v.Parent() != v.Pkg().Scope() && (v.Pos() < fl.Pos() || v.Pos() > fl.End()) {
				r[v] = true
			}
		}
		return true
	})
	return r
}

// procs writes the parts of package proc that do not need Docker or Kubernetes.
func procs(root string, c types.Config) {
	files := parseDir(fset, filepath.Join(root, "internal/proc"))
	c.Check("github.com/kitproj/kit/internal/proc", fset, files, info)
	fs := map[string]*ast.FuncDecl{}
	for _, f := range files {
		for _, d := range f.Decls {
			if d, ok := d.(*ast.FuncDecl); ok {
				k := d.Name.Name
				if d.Recv != nil {
					k = strings.TrimPrefix(src(d.Recv.List[0].Type), "*") + "." + k
				}
				fs[k] = d
			}
		}
	}
	for _, k := range []string{"New", "host.Run", "host.stop", "container.createBinds", "sortUnstructureds"} {
		if fs[k] == nil {
			die("no function %s in package proc", k)
		}
	}
	// New: the name of the type of the process
	t := newTr()
	ast.Inspect(fs["New"].Body, func(n ast.Node) bool {
		if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) == 1 {
			if u, ok := r.Results[0].(*ast.UnaryExpr); ok {
				if l, ok := u.X.(*ast.CompositeLit); ok {
					r.Results[0] = &ast.BasicLit{Kind: token.STRING, Value: `"` + src(l.Type) + `"`}
				}
			}
		}
		return true
	})
	fmt.Fprintf(&out, "func procNew(t types.Task) string {\n%s}\n\n", t.block(fs["New"].Body.List))

	// host.Run and host.stop
	t = newTr()
	var ss []ast.Stmt
	for _, s := range fs["host.Run"].Body.List {
		if x := src(s); strings.HasPrefix(x, "ctx, cancel :=") || x == "defer cancel()" || strings.HasPrefix(x, "log :=") || strings.HasPrefix(x, "h.pid") || strings.HasPrefix(x, "cmd.Stdout") || strings.HasPrefix(x, "cmd.Stderr") {
			continue
		}
		ss = append(ss, s)
	}
	b := ""
	for _, s := range ss {
		x := src(s)
		if a, ok := s.(*ast.AssignStmt); ok && src(a.Lhs[0]) == "cmd.SysProcAttr" {
			if strings.Contains(strings.ReplaceAll(x, " ", ""), "Setpgid:true") {
				b += "cmd.Setpgid = true\n"
			}
			continue
		}
		if g, ok := s.(*ast.GoStmt); ok {
			stop := "none"
			ast.Inspect(g, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok && src(c.Fun) == "h.stop" {
					stop = t.expr(c.Args[0])
				}
				return true
			})
			b += "ze.stopper(" + stop + ")\n"
			continue
		}
		b += strings.ReplaceAll(t.stmt(s), "cmd.Process.Pid", "ze.pid") + "\n"
	}
	fmt.Fprintf(&out, "func hostRun(ze *Env, h *host) error {\n%s}\n\n", b)
	ss = nil
	for _, s := range fs["host.stop"].Body.List {
		if strings.HasPrefix(src(s), "log :=") {
			continue
		}
		if a, ok := s.(*ast.AssignStmt); ok && strings.HasPrefix(src(a.Rhs[0]), "os.FindProcess(") {
			a.Lhs = a.Lhs[1:]
		}
		ss = append(ss, s)
	}
	fmt.Fprintf(&out, "func hostStop(ze *Env, h *host, pid int) error {\n%s}\n\n", t.block(ss))
	fmt.Fprintf(&out, "func createBinds(c *container) ([]string, error) {\n%s}\n\n", t.block(fs["container.createBinds"].Body.List))

	// sortUnstructureds, on the kinds
	b = src(fs["sortUnstructureds"].Body)
	b = strings.ReplaceAll(b, ".GetKind()", "")
	fmt.Fprintf(&out, "func sortKinds(uns []string) %s\n\n", b)
}

// conc writes package conc: the methods of TaskNode and logWriter with their locks,
// and the shutdown of the main loop, for //lean:system programs.
func conc(core string, need func(string) *ast.FuncDecl, funcs map[string]*ast.FuncDecl) {
	var o strings.Builder
	o.WriteString("// Code made by verify/extract from internal/*.go. DO NOT EDIT.\npackage conc\n\nimport \"sync\"\n\n")
	o.WriteString("type TaskNode struct {\nPhase, Message string\ngen, cancel int\nstatus sync.RWMutex\n}\n\ntype logWriter struct {\nbuffer int\nmu sync.Mutex\n}\n\n")
	for _, m := range []string{"setStatus", "markStalled", "unstall", "nextGen", "getGen", "getPhase", "getMessage", "setCancel", "doCancel"} {
		fd := need("TaskNode." + m)
		var ps []string
		for _, f := range fd.Type.Params.List {
			ty := src(f.Type)
			if ty != "string" {
				ty = "int"
			}
			for _, n := range f.Names {
				ps = append(ps, n.Name+" "+ty)
			}
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			fix := func(e *ast.Expr) {
				if c, ok := (*e).(*ast.CallExpr); ok {
					switch src(c.Fun) {
					case "fmt.Sprintf":
						*e = &ast.BasicLit{Kind: token.STRING, Value: `"message"`}
					case "strings.HasSuffix":
						*e = &ast.BinaryExpr{X: c.Args[0], Op: token.EQL, Y: c.Args[1]}
					}
				}
			}
			switch x := n.(type) {
			case *ast.AssignStmt:
				for i := range x.Rhs {
					fix(&x.Rhs[i])
				}
			case *ast.IfStmt:
				fix(&x.Cond)
			case *ast.ExprStmt:
				if src(x) == "cancel()" {
					x.X = ast.NewIdent("zzCancel(cancel)")
				}
			}
			return true
		})
		res := newTr().res(fd.Type)
		fmt.Fprintf(&o, "func (%s *TaskNode) %s(%s)%s %s\n\n", src(fd.Recv.List[0].Names[0]), m, strings.Join(ps, ", "), res, src(fd.Body))
	}
	o.WriteString("func zzCancel(c int) {}\n\n")
	// logWriter.Write: the buffer is a count
	fd := need("logWriter.Write")
	var body []string
	for _, s := range fd.Body.List {
		x := src(s)
		if strings.Contains(x, "prefixSuffixProvider") {
			continue
		}
		body = append(body, x)
	}
	b := strings.Join(body, "\n")
	for _, l := range strings.Split(b, "\n") {
		switch {
		case strings.Contains(l, "lw.logger."):
			l = "zb := lw.buffer\n_ = zb"
		case strings.Contains(l, "lw.buffer.Reset()"):
			l = "lw.buffer = 0"
		case strings.Contains(l, "lw.buffer.WriteByte("):
			l = "lw.buffer++"
		case strings.Contains(l, "return len(p), nil"):
			l = ""
		}
		l = strings.ReplaceAll(l, `'\n'`, "10")
		o.WriteString("")
		body = append(body, l)
	}
	o.WriteString("func (lw *logWriter) Write(p []int) {\n" + strings.Join(body[len(body)-len(strings.Split(b, "\n")):], "\n") + "\n}\n\n")
	// the shutdown
	n := 0
	ast.Inspect(need("RunSubgraph").Body, func(x ast.Node) bool {
		cc, ok := x.(*ast.CommClause)
		if !ok || n > 0 || !strings.Contains(src(cc.Comm), "<-ctx.Done()") {
			return true
		}
		var ss []string
		for _, s := range cc.Body {
			x := src(s)
			if strings.HasPrefix(x, "logger.") {
				continue
			}
			ss = append(ss, x)
			if strings.HasPrefix(x, "close(") {
				n++
				break
			}
		}
		if n > 0 {
			o.WriteString("// S_Shutdown: the tasks that still send events reach wg.Done.\n//\n//lean:system\nfunc S_Shutdown() {\nevents := make(chan int, 1)\nstatusEvents := make(chan int, 1)\nvar wg sync.WaitGroup\nwg.Add(2)\ngo zzSender(events, &wg)\ngo zzSender(statusEvents, &wg)\n" + strings.Join(ss, "\n") + "\n}\n")
		}
		return true
	})
	if n == 0 {
		die("RunSubgraph: no shutdown")
	}
	f := filepath.Join(filepath.Dir(filepath.Dir(core)), "conc", "conc.go")
	g, err := format.Source([]byte(o.String()))
	if err != nil {
		die("package conc does not parse: %v\n%s", err, o.String())
	}
	if err := os.WriteFile(f, g, 0o644); err != nil {
		die("%v", err)
	}
}

// writes tells if a method assigns a field of its receiver.
func writes(fd *ast.FuncDecl) bool {
	r := src(fd.Recv.List[0].Names[0]) + "."
	w := false
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for _, l := range x.Lhs {
				w = w || strings.HasPrefix(src(l), r)
			}
		case *ast.IncDecStmt:
			w = w || strings.HasPrefix(src(x.X), r)
		}
		return true
	})
	return w
}

// recursive functions of a function: var f func(..); f = func(..) {..}
func (t *tr) fn(fd *ast.FuncDecl, suffix string) {
	name := fd.Name.Name
	t.env, t.lift, t.liftN, t.strip = map[types.Object]string{}, map[types.Object]bool{}, map[types.Object]string{}, true
	var recv string
	if fd.Recv != nil {
		r := fd.Recv.List[0]
		rt := src(r.Type)
		if i := strings.Index(rt, "["); i > 0 {
			rt = rt[:i] + suffix
		}
		if rt == "*TaskNode" && !writes(fd) {
			rt = "TaskNode"
		}
		if rt == "dispatches" {
			rt = "*dispatches"
		}
		recv = "(" + src(r.Names[0]) + " " + rt + ") "
	}
	envT := "Z" + name
	if fd.Recv != nil {
		envT += suffix
	}
	var fields []string
	consts := ""
	for _, s := range fd.Body.List {
		if ds, ok := s.(*ast.DeclStmt); ok && ds.Decl.(*ast.GenDecl).Tok == token.CONST {
			consts = t.stmt(s)
		}
	}
	var lits []*ast.FuncLit
	var litObj []types.Object
	var extra, extraArg string
	for _, s := range fd.Body.List {
		a, ok := s.(*ast.AssignStmt)
		if !ok || len(a.Rhs) != 1 {
			continue
		}
		fl, ok := a.Rhs[0].(*ast.FuncLit)
		if !ok {
			continue
		}
		o := obj(a.Lhs[0])
		t.lift[o] = true
		lits, litObj = append(lits, fl), append(litObj, o)
	}
	for i, fl := range lits {
		var vs []types.Object
		for v := range captured(fl) {
			vs = append(vs, v)
		}
		sort.Slice(vs, func(i, j int) bool { return vs[i].Pos() < vs[j].Pos() })
		for _, v := range vs {
			if t.lift[v] || t.env[v] != "" {
				continue
			}
			if p, ok := v.Type().(*types.Pointer); ok && strings.Contains(p.String(), "DAG") {
				if extra == "" {
					extra, extraArg = ", "+v.Name()+" *DAG", ", "+v.Name()
				}
				continue
			}
			fields = append(fields, v.Name()+" "+types.TypeString(v.Type(), func(*types.Package) string { return "" }))
			t.env[v] = "ze." + v.Name()
		}
		_ = i
	}
	pre := ""
	if len(lits) > 0 {
		fmt.Fprintf(&out, "type %s struct {\n%s\n}\n\n", envT, strings.Join(fields, "\n"))
		pre = "ze := &" + envT + "{}\n"
	}
	if len(lits) > 1 {
		die("%s: more than one local function", name)
	}
	for i, fl := range lits {
		ln := envT + "_" + litObj[i].Name()
		if len(lits) == 1 {
			t.liftN[litObj[i]] = ln
		}
		var ps []string
		for _, f := range fl.Type.Params.List {
			for _, n := range f.Names {
				ps = append(ps, n.Name+" "+t.typ(f.Type))
			}
		}
		body := t.block(fl.Body.List)
		// a recursive call has less fuel than its caller
		body = strings.ReplaceAll(body, ln+"(ze", ln+"(fuel-1, ze"+extraArg)
		fmt.Fprintf(&out, "//lean:decreases fuel\nfunc %s(fuel int, ze *%s%s, %s)%s {\nif fuel <= 0 {\npanic(\"fuel\")\n}\n%s%s}\n\n", ln, envT, extra, strings.Join(ps, ", "), t.res(fl.Type), consts, body)
	}
	var ps []string
	for _, f := range fd.Type.Params.List {
		for _, n := range f.Names {
			ps = append(ps, n.Name+" "+t.typ(f.Type))
		}
	}
	body := t.block(fd.Body.List)
	for i := range lits {
		ln := envT + "_" + litObj[i].Name()
		body = strings.ReplaceAll(body, ln+"(ze", ln+"(100, ze"+extraArg)
	}
	fn := name
	if fd.Recv == nil && fd.Type.TypeParams != nil {
		fn += suffix
	}
	fmt.Fprintf(&out, "func %s%s(%s)%s {\n%s%s}\n\n", recv, fn, strings.Join(ps, ", "), t.res(fd.Type), pre, body)
}

func (t *tr) structType(ts *ast.TypeSpec, suffix string) {
	st, ok := ts.Type.(*ast.StructType)
	if !ok {
		fmt.Fprintf(&out, "type %s %s\n\n", ts.Name.Name, src(ts.Type))
		return
	}
	fmt.Fprintf(&out, "type %s%s struct {\n", ts.Name.Name, suffix)
	for _, f := range st.Fields.List {
		ty := src(f.Type)
		if strings.Contains(ty, "sync.") || strings.HasPrefix(ty, "func") {
			continue
		}
		for _, n := range f.Names {
			fmt.Fprintf(&out, "%s %s\n", n.Name, t.typ(f.Type))
		}
	}
	out.WriteString("}\n\n")
}

func main() {
	if len(os.Args) > 4 && os.Args[1] == "defs" {
		defs(os.Args[2], os.Args[3:])
		return
	}
	if len(os.Args) != 4 {
		die("usage: extract core|types <module root> <output file or module>")
	}
	root := os.Args[2]
	if os.Args[1] == "types" {
		for _, p := range []string{"internal/types", "internal/verified/envvar", "internal/verified/hook", "internal/verified/phase"} {
			editPackage(root, os.Args[3], p)
		}
		editUtil(root, os.Args[3])
		return
	}
	files := parseDir(fset, filepath.Join(root, "internal"))
	im := &imp{std: importer.ForCompiler(fset, "source", nil), fset: fset, root: root, got: map[string]*types.Package{}}
	c := types.Config{Importer: im, Error: func(error) {}}
	c.Check("github.com/kitproj/kit/internal", fset, files, info)

	funcs, typs := map[string]*ast.FuncDecl{}, map[string]*ast.TypeSpec{}
	vars := map[string]*ast.ValueSpec{}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				k := d.Name.Name
				if d.Recv != nil {
					r := strings.TrimPrefix(src(d.Recv.List[0].Type), "*")
					if i := strings.Index(r, "["); i > 0 {
						r = r[:i]
					}
					k = r + "." + k
				}
				funcs[k] = d
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						typs[s.Name.Name] = s
					case *ast.ValueSpec:
						vars[s.Names[0].Name] = s
					}
				}
			}
		}
	}
	need := func(k string) *ast.FuncDecl {
		if funcs[k] == nil {
			die("no function %s", k)
		}
		return funcs[k]
	}
	b, n := &tr{node: "bool"}, &tr{node: "TaskNode"}
	if typs["DAG"] == nil || typs["TaskNode"] == nil || vars["colors"] == nil {
		die("no type DAG or TaskNode, or no variable colors")
	}
	b.structType(typs["DAG"], "")
	n.structType(typs["DAG"], "N")
	b.structType(typs["TaskNode"], "")
	b.fn(need("NewDAG"), "")
	n.fn(need("NewDAG"), "N")
	for _, m := range []string{"AddNode", "AddEdge", "findCycle", "Subgraph"} {
		b.fn(need("DAG."+m), "")
	}
	n.fn(need("DAG.AddNode"), "N")
	n.fn(need("DAG.AddEdge"), "N")
	out.WriteString("type childEvent string\n\n")
	b.fn(need("dispatches.fresh"), "")
	b.fn(need("dispatches.record"), "")
	fmt.Fprintf(&out, "var colors = %s\n\n", src(vars["colors"].Values[0]))
	b.fn(need("code"), "")
	b.fn(need("workflowTitle"), "")
	b.fn(need("logWriter.Write"), "")
	for _, m := range []string{"setStatus", "markStalled", "unstall", "nextGen", "getGen", "getPhase", "getMessage", "blocked"} {
		b.fn(need("TaskNode."+m), "")
	}
	probe(need("probeLoop"))
	runSubgraph(need("RunSubgraph"))
	procs(root, c)
	conc(os.Args[3], need, funcs)
	pre := ""
	for _, i := range []string{"errors", "fmt", "maps", "slices", "strings", "strconv", "time", "bytes", "sort"} {
		pre += "import \"" + i + "\"\n"
	}
	pre += "import \"github.com/kitproj/kit/internal/types\"\nimport \"github.com/kitproj/kit/internal/verified/phase\"\nimport \"github.com/kitproj/kit/internal/verified/hook\"\n"
	text := "// Code made by verify/extract from internal/*.go. DO NOT EDIT.\npackage core\n\n" + pre + "\nvar _ = errors.New\n\n" + out.String()
	// drop the imports that nothing uses
	var keep []string
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "import \"") {
			p := strings.Trim(strings.TrimPrefix(l, "import "), "\"")
			if !strings.Contains(out.String(), filepath.Base(p)+".") {
				continue
			}
		}
		if l == "var _ = errors.New" {
			continue
		}
		keep = append(keep, l)
	}
	text = strings.Join(keep, "\n")
	if g, err := format.Source([]byte(text)); err == nil {
		text = string(g)
	} else {
		os.WriteFile(os.Args[3], []byte(text), 0o644)
		die("the rewritten code does not parse: %v", err)
	}
	if err := os.WriteFile(os.Args[3], []byte(text), 0o644); err != nil {
		die("%v", err)
	}
}

func newTr() *tr {
	return &tr{node: "bool", env: map[types.Object]string{}, lift: map[types.Object]bool{}, liftN: map[types.Object]string{}}
}

func probe(fd *ast.FuncDecl) {
	t := newTr()
	body := t.block(fd.Body.List)
	fmt.Fprintf(&out, "func probeLoop(ze *Env, probe types.Probe) {\n%s}\n\n", body)
}

// envName gives the field of Env for a variable of RunSubgraph. Where the type is
// enough, the name of the variable does not matter.
func envName(v types.Object) string {
	ty := v.Type().String()
	switch {
	case isNode(v.Type()):
		return "ze.node"
	case strings.Contains(ty, "DAG[*"):
		return "ze.subgraph"
	case strings.HasSuffix(ty, "internal.dispatches"):
		return "ze.lastRuns"
	case strings.HasSuffix(ty, "types.Workflow"):
		return "ze.wf"
	}
	return "ze." + v.Name()
}

func runSubgraph(fd *ast.FuncDecl) {
	t := newTr()
	outer := func(from, to token.Pos) {
		// the variables of RunSubgraph that are declared outside the piece
		ast.Inspect(fd, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if v, ok := info.Defs[id].(*types.Var); ok && !v.IsField() && (v.Pos() < from || v.Pos() > to) && !dropDefs[v.Name()] {
					t.env[v] = envName(v)
				}
			}
			return true
		})
	}
	body := fd.Body.List
	// 1. the checks and the subgraph, up to the terminal title
	end := -1
	for i, s := range body {
		if strings.HasPrefix(src(s), "setTerminalTitle(") {
			end = i
			break
		}
	}
	if end < 0 {
		die("RunSubgraph: no end of the first part")
	}
	outer(fd.Body.Pos(), body[end].Pos())
	ast.Inspect(fd, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "subgraph" && info.Defs[id] != nil {
			t.env[info.Defs[id]] = "ze.subgraph"
		}
		return true
	})
	first := t.block(body[:end])
	fmt.Fprintf(&out, "func runStart(ze *Env) error {\nname := \"wf\"\n_ = name\n%s\nreturn nil\n}\n\n", first)

	// the closures of RunSubgraph: the UI and the stall timer
	found := 0
	for _, st := range body[end:] {
		t.env = map[types.Object]string{}
		ast.Inspect(st, func(n ast.Node) bool {
			var f *ast.FuncLit
			name := ""
			switch x := n.(type) {
			case *ast.GoStmt, *ast.SelectStmt:
				return false
			case *ast.AssignStmt:
				if len(x.Rhs) != 1 {
					return true
				}
				if src(x.Lhs[0]) == "sendStatus" {
					f, _ = x.Rhs[0].(*ast.FuncLit)
					name = "z_sendStatus"
				}
				if c, ok := x.Rhs[0].(*ast.CallExpr); ok && src(c.Fun) == "time.AfterFunc" && strings.HasPrefix(src(x.Lhs[0]), "stallTimers[") {
					f, _ = c.Args[1].(*ast.FuncLit)
					name = "z_stall"
				}
			}
			if f != nil {
				for v := range captured(f) {
					if isNode(v.Type()) {
						t.env[v] = "ze.node"
					} else if v.Name() != "sendStatus" {
						t.env[v] = "ze." + v.Name()
					}
				}
				t.emitFunc(name, f, "")
				found++
			}
			return true
		})
	}
	if found != 2 {
		die("RunSubgraph: no sendStatus or no stall timer")
	}

	// 2. the cases of the main loop
	var loop *ast.SelectStmt
	for _, s := range body[end:] {
		if f, ok := s.(*ast.ForStmt); ok && f.Cond == nil && len(f.Body.List) == 1 {
			loop, _ = f.Body.List[0].(*ast.SelectStmt)
		}
	}
	if loop == nil {
		die("RunSubgraph: no main loop")
	}
	var finish, poison, start []ast.Stmt
	for _, c := range loop.Body.List {
		cc := c.(*ast.CommClause)
		cm := src(cc.Comm)
		if strings.Contains(cm, "ctx.Done()") {
			for i, s := range cc.Body {
				if strings.HasPrefix(src(s), "close(") {
					finish = cc.Body[i+1:]
				}
			}
		} else if strings.Contains(cm, "<-events") && len(cc.Body) == 1 {
			ts, ok := cc.Body[0].(*ast.TypeSwitchStmt)
			if !ok {
				die("RunSubgraph: no type switch on the event")
			}
			for _, k := range ts.Body.List {
				kc := k.(*ast.CaseClause)
				for _, e := range kc.List {
					switch src(e) {
					case "struct{}":
						poison = kc.Body
					case "string":
						start = kc.Body
					}
				}
			}
		}
	}
	if finish == nil || poison == nil || start == nil {
		die("RunSubgraph: a case of the main loop is missing")
	}
	piece := func(name, sig, ret string, ss []ast.Stmt) {
		t.env = map[types.Object]string{}
		outer(ss[0].Pos(), ss[len(ss)-1].End())
		s := t.block(ss)
		s = strings.ReplaceAll(s, "zcontinue", "return")
		fmt.Fprintf(&out, "func %s(ze *Env%s) %s {\n%s\n}\n\n", name, sig, ret, s)
	}
	piece("runFinish", "", "error", finish)
	piece("runPoison", "", "", poison)
	// continue at the top of the case goes on with the main loop
	var g *ast.GoStmt
	for _, s := range start {
		if x, ok := s.(*ast.GoStmt); ok {
			g = x
		}
	}
	if g == nil {
		die("RunSubgraph: no goroutine for a task")
	}
	for _, s := range start {
		if i, ok := s.(*ast.IfStmt); ok {
			for j, u := range i.Body.List {
				if b, ok := u.(*ast.BranchStmt); ok && b.Tok == token.CONTINUE {
					i.Body.List[j] = &ast.ReturnStmt{Return: b.Pos()}
				}
			}
		}
	}
	piece("runEvent", ", x any", "", start)

	// 3. the goroutine of a task
	fl := g.Call.Fun.(*ast.FuncLit)
	t.env = map[types.Object]string{}
	outer(fl.Body.Pos(), fl.End())
	for _, f := range fl.Type.Params.List {
		for _, n := range f.Names {
			t.env[info.Defs[n]] = "ze." + n.Name
		}
	}
	type lit struct {
		n string
		f *ast.FuncLit
	}
	var lits []lit
	ast.Inspect(fl.Body, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Rhs) != 1 {
			return true
		}
		f, ok := a.Rhs[0].(*ast.FuncLit)
		if !ok {
			return true
		}
		o := obj(a.Lhs[0])
		t.lift[o] = true
		t.liftN[o] = "z_" + o.Name()
		lits = append(lits, lit{"z_" + o.Name(), f})
		for v := range captured(f) {
			if t.env[v] == "" && !dropDefs[v.Name()] {
				t.env[v] = envName(v)
			}
		}
		return true
	})
	nbuf := 0
	ast.Inspect(fl.Body, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && src(c.Fun) == "funcWriter" {
			t.emitFunc("z_buf", c.Args[0].(*ast.FuncLit), "")
			nbuf++
		}
		return true
	})
	if nbuf != 1 {
		die("RunSubgraph: no funcWriter")
	}
	for _, l := range lits {
		t.emitFunc(l.n, l.f, "")
	}
	t.inBody = true
	s := t.block(fl.Body.List)
	fmt.Fprintf(&out, "func runTask(ze *Env) {\n%szDefers(ze)\n}\n\n", s)
	d := ""
	for i, x := range t.defers {
		d += fmt.Sprintf("case %d:\n%s\n", i, x)
	}
	fmt.Fprintf(&out, "func zDefer(ze *Env, i int) {\nswitch i {\n%s}\n}\n\n", d)
}

// editPackage copies a package. It changes only what go2lean cannot translate:
// for loops get fuel, append(a, ..) as an expression becomes catS(a, ..), a slice is
// compared with nil by its length, and files become inputs of the model (zz_env.go).
func editPackage(root, dst, p string) {
	dir := filepath.Join(root, p)
	files := parseDir(fset, dir)
	im := &imp{std: importer.ForCompiler(fset, "source", nil), fset: fset, root: root, got: map[string]*types.Package{}}
	c := types.Config{Importer: im, Error: func(error) {}}
	c.Check("github.com/kitproj/kit/"+p, fset, files, info)
	if err := os.MkdirAll(filepath.Join(dst, p), 0o755); err != nil {
		die("%v", err)
	}
	for _, f := range files {
		name := fset.Position(f.Pos()).Filename
		data, err := os.ReadFile(name)
		if err != nil {
			die("%v", err)
		}
		type edit struct {
			from, to int
			s        string
		}
		var es []edit
		off := func(p token.Pos) int { return fset.Position(p).Offset }
		rep := func(n ast.Node, s string) { es = append(es, edit{off(n.Pos()), off(n.End()), s}) }
		self := map[*ast.CallExpr]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if len(x.Lhs) == 1 && len(x.Rhs) == 1 {
					if c, ok := x.Rhs[0].(*ast.CallExpr); ok && src(c.Fun) == "append" && src(c.Args[0]) == src(x.Lhs[0]) {
						self[c] = true
					}
				}
			case *ast.ForStmt:
				seq++
				v := fmt.Sprintf("zf%d", seq)
				es = append(es, edit{off(x.Pos()), off(x.Pos()), v + " := 1000\n//lean:decreases " + v + "\n"},
					edit{off(x.Body.Lbrace) + 1, off(x.Body.Lbrace) + 1, "\nif " + v + " <= 0 {\npanic(\"fuel\")\n}\n" + v + "--\n"})
			case *ast.SelectorExpr:
				if src(x) == "metav1.Duration" {
					rep(x, "zzDuration")
				}
			case *ast.BinaryExpr:
				if src(x.Y) == "nil" && isSlice(typeOf(x.X)) {
					rep(x, map[string]string{"==": "(len(" + src(x.X) + ") == 0)", "!=": "(len(" + src(x.X) + ") > 0)"}[x.Op.String()])
					return false
				}
			case *ast.DeferStmt:
				if src(x.Call.Fun) == "file.Close" {
					rep(x, "")
					return false
				}
			case *ast.CompositeLit:
				if src(x.Type) == "time.Time" {
					rep(x, "zzTime(0)")
				}
			case *ast.CallExpr:
				switch fn := src(x.Fun); fn {
				case "append":
					if !self[x] && typeOf(x.Args[0]).String() == "[]string" {
						rep(x.Fun, "catS")
					}
				case "os.Open", "os.Stat", "time.Now":
					rep(x.Fun, "zz"+strings.TrimPrefix(strings.TrimPrefix(fn, "os."), "time."))
				case "bufio.NewScanner":
					rep(x.Args[0], "strings.NewReader("+src(x.Args[0])+")")
				case "fmt.Errorf":
					for _, a := range x.Args[1:] {
						if typeOf(a).String() == "error" {
							rep(x, `errors.New("wrapped")`)
							return false
						}
					}
				}
			}
			return true
		})
		sort.SliceStable(es, func(i, j int) bool { return es[i].from > es[j].from })
		s := string(data)
		for _, e := range es {
			s = s[:e.from] + e.s + s[e.to:]
		}
		// imports
		fs2 := token.NewFileSet()
		g, err := parser.ParseFile(fs2, name, s, 0)
		if err != nil {
			die("the rewritten %s does not parse: %v", name, err)
		}
		used := map[string]bool{}
		ast.Inspect(g, func(n ast.Node) bool {
			if x, ok := n.(*ast.SelectorExpr); ok {
				used[src(x.X)] = true
			}
			return true
		})
		var ims []ast.Spec
		have := map[string]bool{}
		for _, i := range g.Imports {
			b := filepath.Base(strings.Trim(i.Path.Value, "\""))
			if i.Name != nil {
				b = i.Name.Name
			}
			have[b] = true
			if used[b] || b == "_" {
				ims = append(ims, i)
			}
		}
		if used["errors"] && !have["errors"] {
			ims = append(ims, &ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: `"errors"`}})
		}
		if used["strings"] && !have["strings"] {
			ims = append(ims, &ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: `"strings"`}})
		}
		// rebuild the header
		var h strings.Builder
		h.WriteString("package " + g.Name.Name + "\n\n")
		for _, i := range ims {
			h.WriteString("import " + src(i) + "\n")
		}
		start := fs2.Position(g.Name.End()).Offset
		for _, d := range g.Decls {
			if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.IMPORT {
				start = fs2.Position(gd.End()).Offset
			}
		}
		if err := os.WriteFile(filepath.Join(dst, p, filepath.Base(name)), []byte(h.String()+s[start:]), 0o644); err != nil {
			die("%v", err)
		}
	}
}

// editUtil copies package util. A mutex and a semaphore are numbers (zzNew gives a new
// one each time), and a sync.Map is a list of keys and numbers.
func editUtil(root, dst string) {
	r := strings.NewReplacer("&sync.Mutex{}", "0", "new(sync.Mutex)", "0", "*sync.Mutex", "int", "&sync.Map{}", "zzMap{}", "*sync.Map", "zzMap", "sync.Map", "zzMap",
		"semaphore.NewWeighted(", "int(", ".(*semaphore.Weighted)", "", "*semaphore.Weighted", "int", "runtime.NumCPU()", "8", ".(*sync.Mutex)", "", "(s Semaphores)", "(s *Semaphores)",
		"func GetMutex(", "func GetMutex(locks *zzMap, ", ": seatPerKey", ": maps.Clone(seatPerKey)")
	var b strings.Builder
	b.WriteString("package util\n\nimport \"maps\"\n\nvar _ = maps.Clone[map[string]int]\n\n")
	for _, f := range parseDir(fset, filepath.Join(root, "internal/util")) {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && (g.Tok == token.IMPORT || g.Tok == token.VAR) {
				continue
			}
			b.WriteString(r.Replace(src(d)) + "\n\n")
		}
	}
	if err := os.MkdirAll(filepath.Join(dst, "internal/util"), 0o755); err != nil {
		die("%v", err)
	}
	if err := os.WriteFile(filepath.Join(dst, "internal/util/util.go"), []byte(b.String()), 0o644); err != nil {
		die("%v", err)
	}
}

// defs prints, for a definition of the first model file, the definitions that it
// uses, also in the other files: the proofs unfold them all.
func defs(name string, files []string) {
	body := map[string]string{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			die("%v", err)
		}
		ns, cur := "", ""
		for _, l := range strings.Split(string(data), "\n") {
			w := strings.Fields(l)
			if len(w) == 2 && w[0] == "namespace" {
				ns = w[1] + "."
			}
			if l != "" && l[0] != ' ' {
				cur = ""
				if len(w) > 1 && w[0] == "def" {
					cur = ns + w[1]
				}
			}
			if cur != "" {
				body[cur] += l + "\n"
			}
		}
	}
	seen := map[string]bool{}
	var list []string
	var visit func(string)
	visit = func(n string) {
		if seen[n] {
			return
		}
		seen[n] = true
		list = append(list, n)
		ns := n[:strings.LastIndex(n, ".")]
		for _, w := range strings.FieldsFunc(strings.ReplaceAll(body[n], "_root_.", ""), func(r rune) bool { return strings.ContainsRune(" ()\n,[]{}:", r) }) {
			for p := ns; ; p = p[:strings.LastIndex(p, ".")] {
				if _, ok := body[p+"."+w]; ok {
					visit(p + "." + w)
					break
				}
				if !strings.Contains(p, ".") {
					break
				}
			}
			if _, ok := body[w]; ok {
				visit(w)
			}
		}
	}
	if _, ok := body[name]; !ok {
		die("no definition %s", name)
	}
	visit(name)
	fmt.Println(strings.Join(list, ", "))
}
