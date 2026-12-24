package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// locks makes package locks: the methods of TaskNode that use its status lock,
// from the current source, and small concurrent programs that call them. The
// fields that the methods do not use are left out, the text that Sprintf makes
// is one constant, and the cancel function is a number.
func locks(root, out string) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(root, "internal/task_node.go"), nil, 0)
	if err != nil {
		die("%v", err)
	}
	s := &slicer{fset: fset}
	lock := ""
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.TYPE {
			for _, sp := range g.Specs {
				ts := sp.(*ast.TypeSpec)
				st, ok := ts.Type.(*ast.StructType)
				if !ok || ts.Name.Name != "TaskNode" {
					continue
				}
				for _, fl := range st.Fields.List {
					if len(fl.Names) == 1 && fl.Names[0].Name == "status" {
						lock = s.src(fl.Type)
					}
				}
			}
		}
	}
	if lock != "sync.RWMutex" && lock != "sync.Mutex" {
		die("task_node.go: the status lock is not there any more")
	}
	want := map[string]bool{"setStatus": true, "markStalled": true, "unstall": true, "nextGen": true, "getGen": true, "getPhase": true, "getMessage": true, "setCancel": true, "doCancel": true}
	var o strings.Builder
	fmt.Fprintf(&o, "// Package locks has the methods of TaskNode with their locks. prep makes it.\npackage locks\n\nimport \"sync\"\n\ntype TaskNode struct {\n\tPhase, Message string\n\tgen, cancel int\n\tstatus %s\n}\n", lock)
	seen := 0
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv == nil || !want[fd.Name.Name] {
			continue
		}
		seen++
		t := s.src2(fd)
		t = strings.ReplaceAll(t, "timeout time.Duration", "timeout int")
		t = strings.ReplaceAll(t, "cancel func()", "cancel int")
		t = regexp.MustCompile(`(?m)^\tcancel\(\)$`).ReplaceAllString(t, "\t_ = cancel")
		t = regexp.MustCompile(`fmt\.Sprintf\([^\n]*\)`).ReplaceAllString(t, `"stalled text"`)
		t = regexp.MustCompile(`strings\.HasSuffix\((\w+\.Message), ("\w+")\)`).ReplaceAllString(t, "$1 == $2")
		fmt.Fprintf(&o, "\n%s\n", t)
	}
	if seen != len(want) {
		die("task_node.go: a method of TaskNode is not there any more")
	}
	o.WriteString(`
// Stall: a timer marks a task as stalled while the task ends. The end stays.
//
//lean:system
func Stall() {
	n := &TaskNode{Phase: "running"}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		n.setStatus("succeeded", "end")
		wg.Done()
	}()
	go func() {
		_, _ = n.markStalled(1)
		wg.Done()
	}()
	wg.Wait()
	p := n.getPhase()
	if p != "succeeded" {
		panic("the end of the task is lost")
	}
}

// Output: output comes from a stalled task while the task ends. The end stays.
//
//lean:system
func Output() {
	n := &TaskNode{Phase: "stalled"}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		n.setStatus("failed", "end")
		wg.Done()
	}()
	go func() {
		_, _ = n.unstall()
		wg.Done()
	}()
	wg.Wait()
	p := n.getPhase()
	if p != "failed" {
		panic("the end of the task is lost")
	}
}

// Gens: no gen is lost, and the main loop and the server can read at any time.
//
//lean:system
func Gens() {
	n := &TaskNode{Phase: "running"}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		n.nextGen()
		wg.Done()
	}()
	go func() {
		n.nextGen()
		wg.Done()
	}()
	_ = n.getGen()
	wg.Wait()
	g := n.getGen()
	if g != 2 {
		panic("a gen is lost")
	}
}

// Reads: the readers against the writers.
//
//lean:system
func Reads() {
	n := &TaskNode{Phase: "running"}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		n.setStatus("failed", "end")
		n.setCancel(7)
		wg.Done()
	}()
	_ = n.getPhase()
	_ = n.getMessage()
	n.doCancel()
	wg.Wait()
}
`)
	dir := filepath.Join(out, "internal/locks")
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "locks.go"), []byte(o.String()), 0o644); err != nil {
		die("%v", err)
	}
}
