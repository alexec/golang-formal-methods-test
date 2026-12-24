package main

// proofs.go writes <pkg>_proofs.lean of each package: the proofs by hand of
// verify/hand/<dir>.lean, and one proof for each other function.

import (
	"go/ast"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// callees gives the functions of the package that the function uses
func (p *pkg) callees(k string) []string {
	var l []string
	d := p.decls[k]
	ast.Inspect(d.node, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			for _, m := range p.methods[n.Sel.Name] {
				if m != k {
					l = append(l, m)
				}
			}
		case *ast.Ident:
			if e := p.decls[n.Name]; e != nil && e.tok == "func" && e.key != k && n.Name == e.key {
				l = append(l, e.key)
			}
		}
		return true
	})
	sort.Strings(l)
	return l
}

func bounded(t *target) bool {
	return strings.Contains(strings.Join(t.doc, "\n"), "//lean:requires false")
}

func writeProofs(p *pkg, ts map[string]*target, imports map[string]string, handDir, out string) {
	ns := strings.ReplaceAll(p.dir, "/", ".")
	base := filepath.Base(p.dir)
	hand, _ := os.ReadFile(filepath.Join(handDir, base+".lean"))
	var b strings.Builder
	b.WriteString("import " + ns + "." + base + "_gen\n")
	var im []string
	for _, path := range imports {
		if strings.HasPrefix(path, module) {
			d := strings.TrimPrefix(path, module)
			im = append(im, "import "+strings.ReplaceAll(d, "/", ".")+"."+filepath.Base(d)+"_proofs\n")
		}
	}
	sort.Strings(im)
	b.WriteString(strings.Join(im, "") + "\nopen Go2Lean Std.WP\n\nnamespace " + ns + "\n\n" + string(hand) + "\n")
	done := map[string]bool{}
	var visit func(k string)
	visit = func(k string) {
		if done[k] || !p.need[k] {
			return
		}
		done[k] = true
		cs := p.callees(k)
		for _, c := range cs {
			visit(c)
		}
		if strings.Contains(string(hand), "theorem "+k+".correct ") {
			return
		}
		if ts[p.dir+" "+k] == nil {
			return // copied by name, but not translated
		}
		b.WriteString("theorem " + k + ".correct : " + k + ".spec := by\n  unfold " + k + ".spec\n  intros\n")
		if bounded(ts[p.dir+" "+k]) {
			b.WriteString("  exact Triple.intro (fun h => False.elim h)\n\n")
			return
		}
		// a function with no contract (a new helper): the proof looks into it
		defs := []string{k}
		seen := map[string]bool{k: true}
		for i := 0; i < len(defs); i++ {
			for _, c := range p.callees(defs[i]) {
				if !seen[c] && ts[p.dir+" "+c] != nil && ts[p.dir+" "+c].helper {
					seen[c] = true
					defs = append(defs, c)
				}
			}
		}
		b.WriteString("  go_verify [" + strings.Join(defs, ", ") + "]\ngo_spec " + k + ".correct\n\n")
	}
	for _, k := range p.order {
		if d := p.decls[k]; d.tok == "func" {
			visit(k)
		}
	}
	b.WriteString("end " + ns + "\n")
	if err := os.WriteFile(filepath.Join(out, base+"_proofs.lean"), []byte(b.String()), 0o644); err != nil {
		die("%v", err)
	}
}
