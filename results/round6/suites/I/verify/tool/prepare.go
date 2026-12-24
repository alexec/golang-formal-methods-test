// prepare makes the Go module that go2lean translates, from the CURRENT code.
//
//	prepare <contracts.txt> <source root> <output root> <directory of the proofs by hand>
//
// For each function of contracts.txt it copies the text of the function and of
// every declaration that it uses (found by name in the syntax trees, in any
// file of the package) and puts the //lean: lines before it. So moved
// functions, new files, comments and code that nothing here uses do not
// matter. The copy differs from the source in three ways only:
//   - calls of Lock/Unlock/RLock/RUnlock are left out (a sequential model);
//   - metav1.Duration of Kubernetes is a local struct with the same field;
//   - extract.go makes functions from parts of RunSubgraph (see there).
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const module = "github.com/kitproj/kit/"
const metav1 = "k8s.io/apimachinery/pkg/apis/meta/v1"

type target struct {
	dir, name string
	doc       []string
	loops     map[int][]string
	helper    bool // a function that contracts.txt does not know
}

type decl struct {
	key  string
	node ast.Node
	file *file
	tok  string // "type", "var", "const" or "func"
}

type file struct {
	src     []byte
	fs      *token.FileSet
	af      *ast.File
	imports map[string]string // name -> path
}

type pkg struct {
	dir, name string
	decls     map[string]*decl
	methods   map[string][]string // method name -> keys
	order     []string
	need      map[string]bool
	files     []*file
	extra     string
}

func die(f string, a ...any) { fmt.Fprintf(os.Stderr, "prepare: "+f+"\n", a...); os.Exit(2) }

func recvName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return ""
	}
	t := d.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if ix, ok := t.(*ast.IndexExpr); ok {
		t = ix.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "."
	}
	return "?."
}

var pkgs = map[string]*pkg{}
var srcRoot string

func load(dir string) *pkg {
	if p := pkgs[dir]; p != nil {
		return p
	}
	p := &pkg{dir: dir, decls: map[string]*decl{}, methods: map[string][]string{}, need: map[string]bool{}}
	pkgs[dir] = p
	names, _ := filepath.Glob(filepath.Join(srcRoot, dir, "*.go"))
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		src, err := os.ReadFile(n)
		if err != nil {
			die("%v", err)
		}
		f := &file{src: src, fs: token.NewFileSet(), imports: map[string]string{}}
		if f.af, err = parser.ParseFile(f.fs, n, src, 0); err != nil {
			die("%v", err)
		}
		p.name = f.af.Name.Name
		p.files = append(p.files, f)
		for _, im := range f.af.Imports {
			path, _ := strconv.Unquote(im.Path.Value)
			name := filepath.Base(path)
			if im.Name != nil {
				name = im.Name.Name
			}
			f.imports[name] = path
		}
		add := func(k, tok string, node ast.Node) {
			p.decls[k] = &decl{k, node, f, tok}
			p.order = append(p.order, k)
		}
		for _, d := range f.af.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				k := recvName(d) + d.Name.Name
				if d.Name.Name == "init" {
					k = fmt.Sprintf("init#%d", len(p.order))
				}
				add(k, "func", d)
				if d.Recv != nil {
					p.methods[d.Name.Name] = append(p.methods[d.Name.Name], k)
				}
			case *ast.GenDecl:
				if d.Tok == token.CONST && len(d.Specs) > 1 {
					// a const group can use iota: keep it whole
					k := fmt.Sprintf("const#%d", len(p.order))
					add(k, "group", d)
					for _, s := range d.Specs {
						for _, id := range s.(*ast.ValueSpec).Names {
							p.decls[id.Name] = p.decls[k]
						}
					}
					continue
				}
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						add(s.Name.Name, "type", s)
					case *ast.ValueSpec:
						for i, id := range s.Names {
							if i == 0 {
								add(id.Name, d.Tok.String(), s)
							} else {
								p.decls[id.Name] = p.decls[s.Names[0].Name]
							}
						}
					}
				}
			}
		}
	}
	if len(p.files) == 0 {
		die("no Go files in %s", dir)
	}
	return p
}

// methods that fmt calls without a mention of their name
var implicit = map[string]bool{"String": true, "Error": true, "Unwrap": true, "Format": true, "GoString": true}

func (p *pkg) want(name string) {
	d := p.decls[name]
	if d == nil || p.need[d.key] {
		return
	}
	p.need[d.key] = true
	p.uses(d.file, d.node)
	if d.tok == "type" {
		for m := range implicit {
			p.want(d.key + "." + m)
		}
	}
}

func (p *pkg) uses(f *file, n ast.Node) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if id, ok := n.X.(*ast.Ident); ok {
				if path := f.imports[id.Name]; strings.HasPrefix(path, module) {
					load(strings.TrimPrefix(path, module)).want(n.Sel.Name)
				}
			}
			for _, k := range p.methods[n.Sel.Name] {
				p.want(k)
			}
			for path, q := range pkgs {
				if path != p.dir {
					for _, k := range q.methods[n.Sel.Name] {
						q.want(k)
					}
				}
			}
		case *ast.Ident:
			p.want(n.Name)
		}
		return true
	})
}

type edit struct {
	from, to int
	text     string
}

func apply(src string, base int, es []edit) string {
	sort.SliceStable(es, func(i, j int) bool { return es[i].from > es[j].from })
	for _, e := range es {
		src = src[:e.from-base] + e.text + src[e.to-base:]
	}
	return src
}

func isLock(s ast.Node) bool {
	var c *ast.CallExpr
	switch s := s.(type) {
	case *ast.ExprStmt:
		c, _ = s.X.(*ast.CallExpr)
	case *ast.DeferStmt:
		c = s.Call
	}
	if c == nil || len(c.Args) != 0 {
		return false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	return ok && (sel.Sel.Name == "Lock" || sel.Sel.Name == "Unlock" || sel.Sel.Name == "RLock" || sel.Sel.Name == "RUnlock")
}

func text(f *file, n ast.Node, t *target) string {
	off := func(p token.Pos) int { return f.fs.Position(p).Offset }
	var es []edit
	k := 0
	ast.Inspect(n, func(x ast.Node) bool {
		if x == nil {
			return true
		}
		// go2lean has no %s of a time.Duration: write the String() that fmt calls
		if c, ok := x.(*ast.CallExpr); ok && strings.HasPrefix(path(c.Fun), "fmt.") {
			if fd, ok := n.(*ast.FuncDecl); ok {
				for _, a := range c.Args {
					for _, q := range fd.Type.Params.List {
						for _, id := range q.Names {
							if path(a) == id.Name && path(q.Type) == "time.Duration" {
								es = append(es, edit{off(a.End()), off(a.End()), ".String()"})
							}
						}
					}
				}
			}
		}
		// a result that shares the memory of a field: return a copy
		if r, ok := x.(*ast.ReturnStmt); ok && len(r.Results) == 1 {
			if fd, ok := n.(*ast.FuncDecl); ok && fd.Type.Results != nil && path(fd.Type.Results.List[0].Type) == "Strings" {
				if _, ok := r.Results[0].(*ast.SelectorExpr); ok {
					es = append(es, edit{off(r.Results[0].Pos()), off(r.Results[0].Pos()), "slices.Clone("}, edit{off(r.End()), off(r.End()), ")"})
				}
			}
		}
		if isLock(x) {
			es = append(es, edit{off(x.Pos()), off(x.End()), ""})
			return false
		}
		switch x.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			k++
			if t != nil && len(t.loops[k]) > 0 {
				es = append(es, edit{off(x.Pos()), off(x.Pos()), "\n" + strings.Join(t.loops[k], "\n") + "\n"})
			}
		}
		return true
	})
	from, to := off(n.Pos()), off(n.End())
	return apply(string(f.src[from:to]), from, es)
}

func main() {
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		die("%v", err)
	}
	srcRoot = os.Args[2]
	out := os.Args[3]
	ts := map[string]*target{}
	var cur *target
	var list []*target
	dir, loop := "", 0
	for n, l := range strings.Split(string(raw), "\n") {
		l = strings.TrimSpace(l)
		f := strings.Fields(l)
		switch {
		case l == "" || l[0] == '#':
		case f[0] == "package":
			dir = f[1]
		case f[0] == "func":
			cur = &target{dir: dir, name: f[1], loops: map[int][]string{}}
			ts[dir+" "+f[1]] = cur
			list = append(list, cur)
			loop = 0
		case f[0] == "loop":
			fmt.Sscan(f[1], &loop)
		case l == "helper" && cur != nil:
			cur.helper = true
			cur.doc = append(cur.doc, "//lean:requires false")
		case l == "bounded" && cur != nil:
			cur.doc = append(cur.doc, "//lean:requires false")
		case cur == nil:
			die("contracts.txt:%d: bad line", n+1)
		case loop > 0:
			cur.loops[loop] = append(cur.loops[loop], "//lean:"+l)
		default:
			cur.doc = append(cur.doc, "//lean:"+l)
		}
	}
	for _, t := range list {
		load(t.dir)
	}
	extract()
	bad := false
	for _, t := range list {
		p := load(t.dir)
		if p.decls[t.name] == nil {
			fmt.Fprintf(os.Stderr, "prepare: function %s is not in %s\n", t.name, t.dir)
			bad = true
			continue
		}
		p.want(t.name)
	}
	if bad {
		os.Exit(2)
	}
	for _, p := range pkgs {
		if len(p.need) == 0 {
			continue
		}
		var b strings.Builder
		imports := map[string]string{}
		for _, k := range p.order {
			d := p.decls[k]
			if !p.need[k] {
				continue
			}
			ast.Inspect(d.node, func(n ast.Node) bool {
				if isLock(n) {
					return false
				}
				if s, ok := n.(*ast.SelectorExpr); ok {
					if id, ok := s.X.(*ast.Ident); ok && d.file.imports[id.Name] != "" && id.Obj == nil {
						imports[id.Name] = d.file.imports[id.Name]
					}
				}
				return true
			})
			t := ts[p.dir+" "+k]
			b.WriteString("\n")
			if t != nil {
				b.WriteString(strings.Join(t.doc, "\n") + "\n")
			}
			if d.tok != "func" && d.tok != "group" {
				b.WriteString(d.tok + " ")
			}
			b.WriteString(text(d.file, d.node, t) + "\n")
		}
		if strings.Contains(b.String(), "slices.") {
			imports["slices"] = "slices"
		}
		head := "package " + p.name + "\n\nimport (\n"
		var ns []string
		for n := range imports {
			ns = append(ns, n)
		}
		sort.Strings(ns)
		for _, n := range ns {
			path := imports[n]
			if path == metav1 {
				path = module + "metav1"
			}
			head += fmt.Sprintf("\t%s %q\n", n, path)
		}
		d := filepath.Join(out, p.dir)
		if err := os.MkdirAll(d, 0o755); err != nil {
			die("%v", err)
		}
		if err := os.WriteFile(filepath.Join(d, filepath.Base(p.dir)+".go"), []byte(head+")\n"+b.String()), 0o644); err != nil {
			die("%v", err)
		}
		writeProofs(p, ts, imports, os.Args[4], d)
	}
	os.MkdirAll(filepath.Join(out, "metav1"), 0o755)
	os.WriteFile(filepath.Join(out, "metav1", "metav1.go"), []byte("// Package metav1 stands for "+metav1+".\npackage metav1\n\nimport \"time\"\n\n// Duration has the one field of metav1.Duration.\ntype Duration struct{ Duration time.Duration }\n"), 0o644)
	os.WriteFile(filepath.Join(out, "go.mod"), []byte("module github.com/kitproj/kit\n\ngo 1.26.0\n"), 0o644)
}
