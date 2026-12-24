// Command slicer cuts a self-contained Go module out of the kit source tree.
//
//	slicer <repo> <stubs> <out> root...
//
// A root is pkg.Func or pkg.Type.Method, with pkg relative to internal/
// ("." is internal itself). The output has each root, everything it uses
// from this module, and nothing else. Function bodies are copied from the
// current source; the only rewrites are:
//   - struct fields that no kept function uses are dropped, and struct tags;
//   - an import that has a package under <stubs> is redirected to it;
//   - fmt.Sprintf with a constant format becomes a concatenation: %s or %v of
//     a string is the string, any other verb is an unspecified string.
package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/printer"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const mod = "github.com/kitproj/kit"
const stubPrefix = mod + "/stubs/"

type pkg struct {
	path  string
	files []*ast.File
	info  *types.Info
	tpkg  *types.Package
}

type world struct {
	repo, stubs string
	fset        *token.FileSet
	pkgs        map[string]*pkg
	std         types.Importer
	keep        map[types.Object]bool
	queue       []types.Object
	where       map[types.Object]*pkg
	decl        map[types.Object]ast.Node
}

func die(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "slicer: "+f+"\n", a...)
	os.Exit(2)
}

func (w *world) dirOf(path string) string {
	if s, ok := strings.CutPrefix(path, stubPrefix); ok {
		return filepath.Join(w.stubs, s)
	}
	return filepath.Join(w.repo, strings.TrimPrefix(path, mod+"/"))
}

// target gives the path that an import is resolved to.
func (w *world) target(path string) string {
	if strings.HasPrefix(path, mod+"/") {
		return path
	}
	if st, err := os.Stat(filepath.Join(w.stubs, path)); err == nil && st.IsDir() {
		return stubPrefix + path
	}
	return path
}

func (w *world) Import(path string) (*types.Package, error) {
	path = w.target(path)
	if strings.HasPrefix(path, mod+"/") {
		p := w.load(path)
		return p.tpkg, nil
	}
	if path == "sync" {
		return w.std.Import(path)
	}
	// no model: names from here do not resolve, and a kept function that uses one is refused
	p := types.NewPackage(path, filepath.Base(path))
	p.MarkComplete()
	return p, nil
}

func (w *world) load(path string) *pkg {
	if p, ok := w.pkgs[path]; ok {
		return p
	}
	dir := w.dirOf(path)
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	p := &pkg{path: path, info: &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
		Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
	}}
	w.pkgs[path] = p
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(w.fset, n, nil, parser.SkipObjectResolution)
		if err != nil {
			die("%v", err)
		}
		p.files = append(p.files, f)
	}
	if len(p.files) == 0 {
		die("no Go files for %s", path)
	}
	conf := types.Config{Importer: w, Error: func(error) {}, FakeImportC: true}
	p.tpkg, _ = conf.Check(path, w.fset, p.files, p.info)
	for _, f := range p.files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				o := p.info.Defs[d.Name]
				w.where[o], w.decl[o] = p, d
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						o := p.info.Defs[s.Name]
						w.where[o], w.decl[o] = p, s
					case *ast.ValueSpec:
						for _, n := range s.Names {
							o := p.info.Defs[n]
							w.where[o], w.decl[o] = p, s
						}
					}
				}
			}
		}
	}
	return p
}

func origin(o types.Object) types.Object {
	switch x := o.(type) {
	case *types.Func:
		return x.Origin()
	case *types.Var:
		return x.Origin()
	}
	return o
}

func (w *world) use(o types.Object) {
	if o == nil {
		return
	}
	o = origin(o)
	if w.keep[o] {
		return
	}
	if v, ok := o.(*types.Var); ok && v.IsField() {
		w.keep[o] = true
		w.queue = append(w.queue, o)
		return
	}
	if _, ok := w.decl[o]; ok {
		w.keep[o] = true
		w.queue = append(w.queue, o)
	}
}

// visit marks everything that node uses.
func (w *world) visit(p *pkg, node ast.Node) {
	ast.Inspect(node, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.StructType:
			return false // fields are kept on demand
		case *ast.Ident:
			if o, ok := p.info.Uses[n]; ok {
				w.use(o)
			} else if _, ok := p.info.Defs[n]; !ok && n.Name != "_" {
				// unresolved name: keep going, the slice will not type-check
				fmt.Fprintf(os.Stderr, "slicer: note: %s: unresolved %s\n", w.fset.Position(n.Pos()), n.Name)
			}
		case *ast.SelectorExpr:
			if s, ok := p.info.Selections[n]; ok {
				w.use(s.Obj())
				// embedded fields on the way
				t := s.Recv()
				for _, i := range s.Index()[:len(s.Index())-1] {
					if pt, ok := t.Underlying().(*types.Pointer); ok {
						t = pt.Elem()
					}
					if st, ok := t.Underlying().(*types.Struct); ok {
						w.use(st.Field(i))
						t = st.Field(i).Type()
					}
				}
			}
		}
		return true
	})
}

// canonical names the local variables of each kept function l0, l1, ... in
// order of declaration (receiver and parameters first), so that the proofs do
// not depend on the names in the source.
func (w *world) canonical() {
	for o, d := range w.decl {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || !w.keep[o] {
			continue
		}
		p := w.where[o]
		names := map[types.Object]string{}
		ast.Inspect(fd, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name != "_" {
				if v, ok := p.info.Defs[id].(*types.Var); ok && !v.IsField() {
					names[v] = fmt.Sprintf("l%d", len(names))
				}
			}
			return true
		})
		ast.Inspect(fd, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if s, ok := names[p.info.Defs[id]]; ok {
					id.Name = s
				} else if s, ok := names[p.info.Uses[id]]; ok {
					id.Name = s
				}
			}
			return true
		})
	}
}

func (w *world) fieldNode(o types.Object) (*pkg, *ast.Field) {
	for _, p := range w.pkgs {
		if p.tpkg != o.Pkg() {
			continue
		}
		var got *ast.Field
		for _, f := range p.files {
			ast.Inspect(f, func(n ast.Node) bool {
				if st, ok := n.(*ast.StructType); ok {
					for _, fl := range st.Fields.List {
						for _, nm := range fl.Names {
							if p.info.Defs[nm] == o {
								got = fl
							}
						}
						if len(fl.Names) == 0 && fl.Type.Pos() <= o.Pos() && o.Pos() < fl.Type.End() {
							got = fl
						}
					}
				}
				return true
			})
		}
		return p, got
	}
	return nil, nil
}

// sprintf rewrites fmt.Sprintf calls with a constant format.
func sprintf(p *pkg, c *ast.CallExpr) ast.Expr {
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "Sprintf" || len(c.Args) == 0 {
		return nil
	}
	if id, ok := s.X.(*ast.Ident); !ok || id.Name != "fmt" {
		return nil
	}
	tv := p.info.Types[c.Args[0]]
	if tv.Value == nil || tv.Value.Kind() != constant.String {
		return nil
	}
	f := constant.StringVal(tv.Value)
	var parts []ast.Expr
	lit := ""
	flush := func() {
		if lit != "" {
			parts = append(parts, &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(lit)})
			lit = ""
		}
	}
	arg := 1
	for i := 0; i < len(f); i++ {
		if f[i] != '%' {
			lit += string(f[i])
			continue
		}
		i++
		if i >= len(f) {
			return nil
		}
		if f[i] == '%' {
			lit += "%"
			continue
		}
		if !strings.ContainsRune("svdq", rune(f[i])) || arg >= len(c.Args) {
			return nil
		}
		flush()
		a := c.Args[arg]
		arg++
		t := p.info.Types[a].Type
		if b, ok := t.(*types.Basic); ok && b.Info()&types.IsString != 0 && (f[i] == 's' || f[i] == 'v') {
			parts = append(parts, a)
		} else {
			parts = append(parts, &ast.CallExpr{Fun: &ast.SelectorExpr{X: ast.NewIdent("fmt"), Sel: ast.NewIdent("Unspecified")}})
		}
	}
	flush()
	if arg != len(c.Args) || len(parts) == 0 {
		return nil
	}
	e := parts[0]
	for _, x := range parts[1:] {
		e = &ast.BinaryExpr{X: e, Op: token.ADD, Y: x}
	}
	return &ast.ParenExpr{X: e}
}

func main() {
	if len(os.Args) < 5 {
		die("usage: slicer repo stubs out root...")
	}
	w := &world{repo: os.Args[1], stubs: os.Args[2], fset: token.NewFileSet(), pkgs: map[string]*pkg{},
		keep: map[types.Object]bool{}, where: map[types.Object]*pkg{}, decl: map[types.Object]ast.Node{}}
	w.std = importer.ForCompiler(w.fset, "source", nil)
	out := os.Args[3]
	for _, r := range os.Args[4:] {
		i := strings.Index(r, ":")
		path := mod + "/internal"
		if r[:i] != "." {
			path += "/" + r[:i]
		}
		p := w.load(path)
		if p.tpkg == nil {
			die("%s does not load", path)
		}
		tn, m, isM := strings.Cut(r[i+1:], ".")
		o := p.tpkg.Scope().Lookup(tn)
		if o == nil {
			die("%s: not found", r)
		}
		if isM {
			n, ok := o.Type().(*types.Named)
			if !ok {
				die("%s: not a defined type", r)
			}
			o = nil
			for k := 0; k < n.NumMethods(); k++ {
				if n.Method(k).Name() == m {
					o = n.Method(k)
				}
			}
			if o == nil {
				die("%s: no such method", r)
			}
		}
		w.use(o)
	}
	for len(w.queue) > 0 {
		o := w.queue[0]
		w.queue = w.queue[1:]
		if v, ok := o.(*types.Var); ok && v.IsField() {
			if p, f := w.fieldNode(o); f != nil {
				w.visit(p, f.Type)
			}
			continue
		}
		w.visit(w.where[o], w.decl[o])
	}
	w.canonical()
	// emit
	if err := os.MkdirAll(out, 0o755); err != nil {
		die("%v", err)
	}
	os.WriteFile(filepath.Join(out, "go.mod"), []byte("module "+mod+"\n\ngo 1.26\n"), 0o644)
	for path, p := range w.pkgs {
		if s, ok := strings.CutPrefix(path, stubPrefix); ok {
			// stubs are copied whole
			for i, f := range p.files {
				var b strings.Builder
				if err := printer.Fprint(&b, w.fset, f); err != nil {
					die("%v", err)
				}
				txt := strings.ReplaceAll(b.String(), "import \"time\"", "import \""+stubPrefix+"time\"")
				dir := filepath.Join(out, "stubs", s)
				os.MkdirAll(dir, 0o755)
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("stub%d.go", i)), []byte(txt), 0o644); err != nil {
					die("%v", err)
				}
			}
			continue
		}
		type item struct {
			pos  token.Pos
			node ast.Decl
		}
		var items []item
		for o, d := range w.decl {
			if w.where[o] != p || !w.keep[o] {
				continue
			}
			switch d := d.(type) {
			case *ast.FuncDecl:
				d.Doc = nil
				items = append(items, item{d.Pos(), d})
			case *ast.TypeSpec:
				d.Doc, d.Comment = nil, nil
				items = append(items, item{d.Pos(), &ast.GenDecl{Tok: token.TYPE, Specs: []ast.Spec{d}}})
			case *ast.ValueSpec:
				d.Doc, d.Comment = nil, nil
				tok := token.VAR
				if _, ok := o.(*types.Const); ok {
					tok = token.CONST
				}
				dup := false
				for _, it := range items {
					dup = dup || it.pos == d.Pos()
				}
				if !dup {
					items = append(items, item{d.Pos(), &ast.GenDecl{Tok: tok, Specs: []ast.Spec{d}}})
				}
			}
		}
		if len(items) == 0 {
			continue
		}
		sort.Slice(items, func(i, j int) bool { return items[i].pos < items[j].pos })
		imports := map[string]string{} // name -> path
		for _, it := range items {
			ast.Inspect(it.node, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.StructType:
					var fl []*ast.Field
					for _, f := range n.Fields.List {
						f.Tag, f.Doc, f.Comment = nil, nil, nil
						if len(f.Names) == 0 {
							for o := range w.keep {
								if v, ok := o.(*types.Var); ok && v.IsField() && v.Embedded() && f.Type.Pos() <= v.Pos() && v.Pos() < f.Type.End() {
									fl = append(fl, f)
									break
								}
							}
							continue
						}
						var ns []*ast.Ident
						for _, nm := range f.Names {
							if w.keep[p.info.Defs[nm]] {
								ns = append(ns, nm)
							}
						}
						if ns != nil {
							f.Names = ns
							fl = append(fl, f)
						}
					}
					n.Fields.List = fl
				case *ast.CallExpr:
					if e := sprintf(p, n); e != nil {
						// (string)(concatenation)
						n.Fun = ast.NewIdent("string")
						n.Args = []ast.Expr{e}
					}
				}
				return true
			})
		}
		for _, it := range items {
			ast.Inspect(it.node, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					if pn, ok := p.info.Uses[id].(*types.PkgName); ok {
						imports[pn.Name()] = w.target(pn.Imported().Path())
					} else if id.Name == "fmt" && p.info.Uses[id] == nil && p.info.Defs[id] == nil {
						imports["fmt"] = stubPrefix + "fmt"
					}
				}
				return true
			})
		}
		var b strings.Builder
		fmt.Fprintf(&b, "package %s\n\n", p.files[0].Name.Name)
		var names []string
		for n := range imports {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(&b, "import %s %q\n", n, imports[n])
		}
		for _, it := range items {
			b.WriteString("\n")
			if err := printer.Fprint(&b, w.fset, it.node); err != nil {
				die("%v", err)
			}
			b.WriteString("\n")
		}
		dir := filepath.Join(out, strings.TrimPrefix(path, mod+"/"))
		os.MkdirAll(dir, 0o755)
		if err := os.WriteFile(filepath.Join(dir, "slice.go"), []byte(b.String()), 0o644); err != nil {
			die("%v", err)
		}
	}
}
