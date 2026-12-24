package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// core makes package core: the files of package internal that go2lean can
// read without the packages for Docker, Kubernetes and HTTP.
func core(root, out string, cs map[string]*contract) {
	dir := filepath.Join(out, "internal", "core")
	os.MkdirAll(dir, 0o755)
	for _, n := range []string{"color.go", "task_node.go", "dispatch.go"} {
		src, err := os.ReadFile(filepath.Join(root, "internal", n))
		if err != nil {
			die("%v", err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), n, src, parser.PackageClauseOnly)
		if err != nil {
			die("%v", err)
		}
		src = bytes.Replace(src, []byte("package "+f.Name.Name), []byte("package core"), 1)
		switch n {
		case "task_node.go":
			// go2lean has no %s of a time.Duration; fmt calls its String method
			src = regexp.MustCompile(`(Sprintf\("[^"]*", )timeout\b`).ReplaceAll(src, []byte("${1}timeout.String()"))
			// go2lean reads a call through a pointer only as a statement
			re := regexp.MustCompile(`(?m)^(\t+)(return .*|if [^;\n]*)\b(n\.(?:Task\.)?\w+\(\))`)
			for i := 0; i < 4; i++ {
				v := string(rune('a'+i)) + "Value"
				src = re.ReplaceAll(src, []byte("${1}"+v+" := ${3}\n${1}${2}"+v))
			}
			// JSON of a local type has no model, and no property here needs it
			src = dropFunc(n, src, "TaskNode.MarshalJSON")
			src = bytes.Replace(src, []byte("\t\"encoding/json\"\n"), nil, 1)
		case "dispatch.go":
			src = dispatch(n, src)
		}
		if err := os.WriteFile(filepath.Join(dir, n), merge("core", n, src, cs), 0o644); err != nil {
			die("%v", err)
		}
	}
}

func dropFunc(file string, src []byte, name string) []byte {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, 0)
	if err != nil {
		die("%v", err)
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && funcName(fd) == name {
			return apply(src, []edit{{fset.Position(fd.Pos()).Offset, fset.Position(fd.End()).Offset, ""}})
		}
	}
	return src
}

// dispatch removes the map of maps, which go2lean cannot read. In fresh, the
// value of d[task] and its presence become parameters. In record, a map of gens
// becomes an opaque value (an int): record may only store it.
func dispatch(file string, src []byte) []byte {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, 0)
	if err != nil {
		die("%v", err)
	}
	s := &slicer{fset: fset}
	var o strings.Builder
	o.WriteString("package core\n")
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		recv := fd.Recv.List[0].Names[0].Name
		var names []string
		for _, p := range fd.Type.Params.List {
			for _, n := range p.Names {
				names = append(names, n.Name)
			}
		}
		if len(names) != 2 {
			die("dispatch.go: %s has other parameters", fd.Name.Name)
		}
		switch funcName(fd) {
		case "dispatches.fresh":
			at := recv + "[" + names[0] + "]"
			val, has := "seenGens", "known"
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				a, ok := n.(*ast.AssignStmt)
				if ok && len(a.Rhs) == 1 && s.src(a.Rhs[0]) == at {
					if len(a.Lhs) == 2 && s.src(a.Lhs[1]) != "_" {
						has = s.src(a.Lhs[1])
					}
					if s.src(a.Lhs[0]) != "_" {
						val = s.src(a.Lhs[0])
					}
				}
				return true
			})
			body := s.src2(fd.Body)
			body = regexp.MustCompile(`(?m)\b\w+(, \w+)? := `+regexp.QuoteMeta(at)+`(; )?`).ReplaceAllString(body, "")
			body = strings.ReplaceAll(body, at, val)
			o.WriteString("\nfunc fresh(" + val + " map[string]int, " + has + " bool, " + names[1] + " map[string]int) bool " + body + "\n")
		case "dispatches.record":
			body := s.src2(fd.Body)
			o.WriteString("\nfunc record(" + recv + " map[string]int, " + names[0] + " string, " + names[1] + " int) " + body + "\n")
		}
	}
	return []byte(o.String())
}
