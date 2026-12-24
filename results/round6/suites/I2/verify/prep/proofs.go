package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var specRE = regexp.MustCompile(`(?m)^abbrev (\S+)\.spec\b`)

// proofs writes the proof file of the package in dir: one theorem for each
// contract of contracts.txt. The functions with no contract have no theorem;
// the proofs of their callers unfold them.
func proofs(root, mod, dir, key string) {
	cs := readContracts(filepath.Join(root, "verify", "contracts.txt"))
	base := filepath.Base(dir)
	gen, err := os.ReadFile(filepath.Join(mod, dir, base+"_gen.lean"))
	if err != nil {
		die("%v", err)
	}
	ns := strings.ReplaceAll(dir, "/", ".")
	var b strings.Builder
	fmt.Fprintf(&b, "import Suite\nimport %s.%s_gen\n", ns, base)
	for _, m := range regexp.MustCompile(`(?m)^import (internal\.\S+)_gen$`).FindAllStringSubmatch(string(gen), -1) {
		if strings.HasSuffix(m[1], ".envvar") { // the only contract that a proof of another package uses
			fmt.Fprintf(&b, "import %s_proofs\n", m[1])
		}
	}
	fmt.Fprintf(&b, "\nopen Go2Lean Std.WP\nset_option maxHeartbeats 1000000\nset_option linter.all false\n\nnamespace %s\n", ns)
	var names, helpers []string
	have := map[string]bool{}
	for _, m := range specRE.FindAllStringSubmatch(string(gen), -1) {
		if c := cs[key+"."+m[1]]; c != nil && !c.trusted() && !c.empty() {
			names = append(names, m[1])
			have[m[1]] = true
		} else if c == nil || !c.trusted() {
			helpers = append(helpers, m[1])
		}
	}
	for k := range cs {
		if n, ok := strings.CutPrefix(k, key+"."); ok && !have[n] && !cs[k].trusted() && !cs[k].empty() {
			die("no model of %s", k)
		}
	}
	for _, n := range names {
		body := fmt.Sprintf("  intros\n  suite [%s]\n", strings.Join(append([]string{n}, helpers...), ", "))
		if s, err := os.ReadFile(filepath.Join(root, "verify", "lean", key+"."+n+".tac")); err == nil {
			body = string(s)
		}
		fmt.Fprintf(&b, "\n-- CONTRACT %s.%s\ntheorem %s.correct : %s.spec := by\n%sgo_spec %s.correct\n#print axioms %s.correct\n", key, n, n, n, body, n, n)
	}
	fmt.Fprintf(&b, "\nend %s\n", ns)
	if err := os.WriteFile(filepath.Join(mod, dir, base+"_proofs.lean"), []byte(b.String()), 0o644); err != nil {
		die("%v", err)
	}
}

func (c *contract) trusted() bool { return len(c.doc) > 0 && c.doc[0] == "//lean:trusted" }

// empty says that the contract promises nothing: it is there for the model.
func (c *contract) empty() bool {
	for _, l := range c.doc {
		if strings.HasPrefix(l, "//lean:ensures") && l != "//lean:ensures true" {
			return false
		}
	}
	return true
}
