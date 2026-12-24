package main

import (
	"bufio"
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type piece struct {
	name, text string
	line       int
}

// genTypes writes the type declarations. Struct fields that no unit mentions are
// left out: they cannot matter to a proof, and they cost a lot of time.
func genTypes(p *pkg, used map[string]bool) (string, error) {
	var b strings.Builder
	err := try(func() {
		t := &tr{inline: map[string]*ast.FuncLit{}}
		var ns []string
		for n := range p.types {
			ns = append(ns, n)
		}
		sort.Strings(ns)
		for _, n := range ns {
			ts := clone(p.types[n])
			if n == "TaskType" || n == "workflowV1" || n == "NamedTask" || n == "Metadata" || n == "Workflow" {
				continue
			}
			ts.Doc, ts.Comment = nil, nil
			if st, ok := ts.Type.(*ast.StructType); ok {
				var keep []*ast.Field
				for _, f := range st.Fields.List {
					f.Tag, f.Doc, f.Comment = nil, nil, nil
					for _, id := range f.Names {
						if used[id.Name] {
							keep = append(keep, f)
							break
						}
					}
				}
				st.Fields.List = keep
			}
			ts.Type = t.expr(ts.Type)
			b.WriteString("type " + n + " " + show(ts.Type) + "\n")
		}
		for _, gd := range p.vals {
			if gd.Tok == token.CONST {
				gd = clone(gd)
				for _, s := range gd.Specs {
					v := s.(*ast.ValueSpec)
					v.Type = t.expr(v.Type)
					v.Doc, v.Comment = nil, nil
				}
				gd.Doc = nil
				b.WriteString(show(gd) + "\n")
			}
		}
	})
	return b.String(), err
}

var errRe = regexp.MustCompile(`Error at: <[^>]*?:(\d+):\d+> (.*)`)

type result struct {
	lines  []int
	msgs   []string
	ran    bool // Gobra gave a verdict
	proofs bool // the errors are verification errors
	raw    string
}

func gobra(dir, file string, limit time.Duration) result {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	c := exec.CommandContext(ctx, "gobra", "-g", filepath.Join(dir, "out"), "-i", file)
	c.WaitDelay = 2 * time.Second
	o, _ := c.CombinedOutput()
	r := result{raw: string(o), proofs: true}
	sc := bufio.NewScanner(strings.NewReader(r.raw))
	for sc.Scan() {
		if m := errRe.FindStringSubmatch(sc.Text()); m != nil {
			n, _ := strconv.Atoi(m[1])
			r.lines = append(r.lines, n)
			r.msgs = append(r.msgs, m[2])
			if !regexp.MustCompile(`might|may `).MatchString(m[2]) || strings.Contains(m[2], "error:") {
				r.proofs = false
			}
		}
		if strings.Contains(sc.Text(), "Gobra found 0 errors") || strings.Contains(sc.Text(), "Gobra found") && len(r.lines) > 0 {
			r.ran = true
		}
	}
	if ctx.Err() != nil {
		r.ran = false
	}
	return r
}

// verify checks the pieces. Pieces that Gobra rejects as ill-formed are taken
// out and the rest is checked again.
func verify(tag, head string, ps []piece, dir string, until time.Time) (viol, undecided []string) {
	d := filepath.Join(dir, tag)
	os.MkdirAll(d, 0o755)
	for round := 0; round < 4; round++ {
		if len(ps) == 0 {
			return viol, undecided
		}
		var b strings.Builder
		b.WriteString(head)
		for i := range ps {
			ps[i].line = strings.Count(b.String(), "\n") + 1
			b.WriteString(ps[i].text + "\n")
		}
		file := filepath.Join(d, "gen.gobra")
		os.WriteFile(file, []byte(b.String()), 0o644)
		r := gobra(d, file, time.Until(until))
		os.WriteFile(filepath.Join(d, fmt.Sprintf("log%d.txt", round)), []byte(r.raw), 0o644)
		if !r.ran && len(r.lines) > 0 && r.proofs {
			undecided = append(undecided, tag+": Gobra did not finish; it reported the errors below before")
		} else if !r.ran {
			return viol, append(undecided, tag+": Gobra gave no verdict in time or crashed")
		}
		if len(r.lines) == 0 {
			fmt.Printf("ok   %s: %d units proved\n", tag, len(ps))
			return viol, undecided
		}
		hit := map[int][]string{}
		for i, l := range r.lines {
			k := -1
			for j := range ps {
				if ps[j].line <= l {
					k = j
				}
			}
			if k < 0 {
				return viol, append(undecided, tag+": error in the stubs or types: "+r.msgs[i])
			}
			hit[k] = append(hit[k], r.msgs[i])
		}
		var rest []piece
		for i := range ps {
			switch {
			case hit[i] == nil:
				rest = append(rest, ps[i])
			case r.proofs:
				viol = append(viol, ps[i].name+": "+strings.Join(hit[i], "; "))
			default:
				undecided = append(undecided, ps[i].name+": "+strings.Join(hit[i], "; "))
			}
		}
		if r.proofs {
			return viol, undecided
		}
		ps = rest
	}
	return viol, append(undecided, tag+": too many rounds")
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		return
	}
	root, dir := os.Args[1], os.Args[2]
	secs, _ := strconv.Atoi(os.Args[3])
	until := time.Now().Add(time.Duration(secs) * time.Second)
	pk := map[string]*pkg{}
	for _, d := range []string{"internal", "internal/types", "internal/proc", "internal/verified/phase", "internal/verified/hook", "internal/verified/envvar"} {
		pk[d] = load(filepath.Join(root, d))
	}
	us := units()
	for _, u := range us {
		if i := strings.LastIndex(u.fn, "."); i >= 0 {
			known[u.fn[i:]] = true
		} else {
			known[u.fn] = true
		}
	}
	var viol, und []string
	node := "type dispatches map[string]map[string]int\ntype TaskNode struct { Name string; Task Task; logFile string; Phase string; Message string; cancel int; gen int; status RWMutex }\n"
	var a []piece
	for _, u := range us {
		s, err := genFunc(pk[u.dir], u.fn, u.sp)
		if err != nil {
			und = append(und, u.name+": "+err.Error())
			continue
		}
		a = append(a, piece{name: u.name, text: s})
	}
	used := map[string]bool{}
	for _, x := range a {
		for _, w := range regexp.MustCompile(`\w+`).FindAllString(x.text, -1) {
			used[w] = true
		}
	}
	ty, err := genTypes(pk["internal/types"], used)
	if err != nil {
		fmt.Println("CANNOT CHECK types:", err)
		os.Exit(2)
	}
	b, e2 := runUnits(pk["internal"])
	und = append(und, e2...)
	if o := os.Getenv("ONLY"); o != "" { // for development: some units only
		re := regexp.MustCompile(o + "|stubs")
		pick := func(ps []piece) (r []piece) {
			for _, x := range ps {
				if re.MatchString(x.name) {
					r = append(r, x)
				}
			}
			return
		}
		a, b = nil, pick(b)
	}
	type res struct{ v, u []string }
	ch := make(chan res, 2)
	go func() { v, u := verify("getters", prelude+ty+node, a, dir, until); ch <- res{v, u} }()
	go func() { v, u := verify("run", prelude, b, dir, until); ch <- res{v, u} }()
	for i := 0; i < 2; i++ {
		r := <-ch
		viol, und = append(viol, r.v...), append(und, r.u...)
	}
	for _, s := range und {
		fmt.Println("CANNOT CHECK", s)
	}
	for _, s := range viol {
		fmt.Println("VIOLATION", s)
	}
	switch {
	case len(viol) > 0:
		os.Exit(1)
	case len(und) > 0:
		os.Exit(2)
	}
	fmt.Println("all checks passed")
}
