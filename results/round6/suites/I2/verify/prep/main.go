// Command prep makes the module that go2lean translates. It copies the current
// Go sources into it and inserts the //lean: contracts of contracts.txt before
// the functions and loops that they name. Nothing in it is a copy of the code.
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type contract struct {
	doc   []string
	loops map[int][]string // loop number -> lines
	used  bool
}

func die(f string, a ...any) { fmt.Fprintf(os.Stderr, "prep: "+f+"\n", a...); os.Exit(2) }

func readContracts(path string) map[string]*contract {
	f, err := os.Open(path)
	if err != nil {
		die("%v", err)
	}
	defer f.Close()
	m := map[string]*contract{}
	var cur *contract
	loop := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		switch {
		case l == "" || strings.HasPrefix(l, "#"):
		case strings.HasPrefix(l, "func "):
			cur = &contract{loops: map[int][]string{}}
			m[strings.TrimPrefix(l, "func ")] = cur
			loop = 0
		case l == "loop":
			loop++
		case loop > 0:
			cur.loops[loop] = append(cur.loops[loop], "//lean:"+l)
		default:
			cur.doc = append(cur.doc, "//lean:"+l)
		}
	}
	return m
}

func funcName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	t := d.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	switch x := t.(type) {
	case *ast.IndexExpr:
		t = x.X
	}
	return t.(*ast.Ident).Name + "." + d.Name.Name
}

type edit struct {
	at, end int
	text    string
}

func apply(src []byte, es []edit) []byte {
	sort.SliceStable(es, func(i, j int) bool { return es[i].at > es[j].at })
	s := string(src)
	for _, e := range es {
		s = s[:e.at] + e.text + s[e.end:]
	}
	return []byte(s)
}

// merge writes src with the contracts of package pkg.
func merge(pkg, file string, src []byte, cs map[string]*contract) []byte {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, parser.ParseComments)
	if err != nil {
		die("%v", err)
	}
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	var es []edit
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		c := cs[pkg+"."+funcName(fd)]
		if c == nil {
			continue
		}
		c.used = true
		es = append(es, edit{off(fd.Pos()), off(fd.Pos()), strings.Join(c.doc, "\n") + "\n"})
		if fd.Doc != nil { // Pos of a FuncDecl is that of its doc comment
			es[len(es)-1].at, es[len(es)-1].end = off(fd.Type.Func), off(fd.Type.Func)
		}
		n := 0
		ast.Inspect(fd.Body, func(x ast.Node) bool {
			switch x.(type) {
			case *ast.ForStmt, *ast.RangeStmt:
				n++
				if ls := c.loops[n]; ls != nil {
					es = append(es, edit{off(x.Pos()), off(x.Pos()), strings.Join(ls, "\n") + "\n"})
				}
			}
			return true
		})
	}
	return apply(src, es)
}

func main() {
	if os.Args[1] == "proofs" {
		proofs(os.Args[2], os.Args[3], os.Args[4], os.Args[5])
		return
	}
	root, out, only := os.Args[1], os.Args[2], os.Args[3]
	cs := readContracts(filepath.Join(root, "verify", "contracts.txt"))
	// package key -> source directory, files (nil: all)
	pkgs := []struct {
		key, dir, out string
		files         []string
	}{
		{"envvar", "internal/verified/envvar", "internal/verified/envvar", nil},
		{"hook", "internal/verified/hook", "internal/verified/hook", nil},
		{"phase", "internal/verified/phase", "internal/verified/phase", nil},
		{"types", "internal/types", "internal/types", nil},
	}
	for _, p := range pkgs {
		if only != "all" && only != p.key {
			continue
		}
		es, err := os.ReadDir(filepath.Join(root, p.dir))
		if err != nil {
			die("%v", err)
		}
		os.MkdirAll(filepath.Join(out, p.out), 0o755)
		for _, e := range es {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			src, err := os.ReadFile(filepath.Join(root, p.dir, e.Name()))
			if err != nil {
				die("%v", err)
			}
			// go2lean has no model of the Kubernetes package: the one type that is
			// used, Duration, comes from a stand-in in the module.
			src = bytes.ReplaceAll(src, []byte(`"k8s.io/apimachinery/pkg/apis/meta/v1"`), []byte(`"github.com/kitproj/kit/internal/metav1"`))
			// "return append(a, b...), err" is an append that go2lean does not
			// read. The slice a is not used after it, so this is the same.
			src = regexp.MustCompile(`(?m)^(\t+)return append\((\w+), (\w+)\.\.\.\), (\w+)$`).ReplaceAll(src, []byte("${1}${2} = append(${2}, ${3}...)\n${1}return ${2}, ${4}"))
			if err := os.WriteFile(filepath.Join(out, p.out, e.Name()), merge(p.key, e.Name(), src, cs), 0o644); err != nil {
				die("%v", err)
			}
		}
	}
	if only == "all" || only == "types" || only == "core" || only == "loop" {
		os.MkdirAll(filepath.Join(out, "internal/metav1"), 0o755)
		if err := os.WriteFile(filepath.Join(out, "internal/metav1/metav1.go"), []byte("// Package metav1 stands in for k8s.io/apimachinery/pkg/apis/meta/v1.\npackage metav1\n\nimport \"time\"\n\ntype Duration struct {\n\tDuration time.Duration\n}\n"), 0o644); err != nil {
			die("%v", err)
		}
	}
	if only == "all" || only == "core" {
		core(root, out, cs)
	}
	if only == "all" || only == "loop" {
		sliceRun(root, out)
	}
	if only == "all" || only == "locks" {
		locks(root, out)
	}
	bad := false
	for k, c := range cs {
		if !c.used && (only == "all" || strings.HasPrefix(k, only+".")) {
			fmt.Fprintf(os.Stderr, "prep: function %s is not in the source any more\n", k)
			bad = true
		}
	}
	if bad {
		os.Exit(2)
	}
}
