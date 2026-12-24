package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var kinds = []string{"start", "end", "listen", "readyq", "liveq", "dead", "watch", "term", "overlap", "cancel", "return", "timeout", "crash", "alive"}

// quote makes a C string without escapes that C reads differently
func quote(s string) string {
	return fmt.Sprintf("%q", strings.Trim(strconv.QuoteToASCII(s), "\""))
}

func fields(s string) []string { return strings.Fields(s) }

// encode turns traces, workflows and values into tables. It compares nothing.
func encode(dir, expected, out string) {
	var b strings.Builder
	var scens []*scenario
	ran := map[string]bool{}
	for _, s := range scenarios() {
		_, err := os.Stat(filepath.Join(dir, s.name, "trace"))
		_, abandoned := os.Stat(filepath.Join(dir, s.name, "abandoned"))
		if err != nil || abandoned == nil {
			if s.defect {
				continue
			}
			fmt.Println("not run:", s.name)
			continue
		}
		scens = append(scens, s)
		ran[s.name] = true
	}
	const maxT = 24
	var events []string
	var off, length []int
	tab := map[string][]string{}
	add := func(name, v string) { tab[name] = append(tab[name], v) }
	num := func(v any) string { return fmt.Sprint(v) }
	b1 := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	got := map[string]string{}
	for _, s := range scens {
		id := map[string]int{"-": 0, "": -1}
		for i, t := range s.tasks {
			id[t.n] = i
		}
		mask := func(names string) int {
			m := 0
			for _, n := range fields(names) {
				if i, ok := id[n]; ok {
					m |= 1 << i
				}
			}
			return m
		}
		keys := map[string]int{}
		key := func(k string) int {
			if k == "" {
				return 0
			}
			if keys[k] == 0 {
				keys[k] = len(keys) + 1
			}
			return keys[k]
		}
		rows := map[string][]string{}
		row := func(n string, v int) { rows[n] = append(rows[n], num(v)) }
		for _, t := range s.tasks {
			kind, policy := 0, map[string]int{"Never": 0, "OnFailure": 1, "Always": 2}[t.policy]
			if t.svc {
				kind = 1
				if t.policy == "" {
					policy = 2
				}
			}
			if t.hook {
				kind = 2
			}
			skipped := mask(s.skipped)>>id[t.n]&1 == 1
			row("KIND", kind)
			row("POLICY", policy)
			row("DEPS", mask(t.d))
			row("TRANSP", b1(skipped || t.noproc || t.svc && t.probe == ""))
			row("NOPROC", b1(t.noproc))
			row("MUT", key(t.mutex))
			row("SEM", key(t.sem))
			row("SEATS", s.seats[t.sem])
			row("TOK", id[t.ok])
			row("TBAD", id[t.bad])
			row("NOK", t.nok)
			row("NBAD", t.nbad)
			row("NLIVE", t.nlive)
		}
		for _, n := range []string{"KIND", "POLICY", "DEPS", "TRANSP", "NOPROC", "MUT", "SEM", "SEATS", "TOK", "TBAD", "NOK", "NBAD", "NLIVE"} {
			v := rows[n]
			if len(v) == 0 {
				v = []string{"0"}
			}
			add(n+"][24", "{"+strings.Join(v, ",")+"}")
		}
		add("SNAME", fmt.Sprintf("%q", s.name))
		add("NT", num(len(s.tasks)))
		add("REQ", num(mask(s.req)))
		add("SKIP", num(mask(s.skipped)))
		add("GOK", num(id[s.gok]))
		add("GBAD", num(id[s.gbad]))
		add("INVALID", num(b1(s.invalid)))
		broken := 0
		for i, t := range s.tasks {
			broken |= b1(t.broken) << i
		}
		add("BROKEN", num(broken))
		add("NORUN", num(b1(s.tasks == nil)))
		add("NOSTART", num(b1(s.nostart || s.tasks == nil)))

		data, err := os.ReadFile(filepath.Join(dir, s.name, "trace"))
		must(err)
		off = append(off, len(events))
		var first int64
		n := 0
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var k, t string
			var v int
			var ms int64
			if line == "" {
				continue
			}
			if _, err := fmt.Sscanf(line, "%s %s %d %d", &k, &t, &v, &ms); err != nil {
				must(fmt.Errorf("%s: bad trace line %q", s.name, line))
			}
			op := -1
			for i, x := range kinds {
				if x == k {
					op = i
				}
			}
			ti, ok := id[t]
			if op < 0 || !ok {
				must(fmt.Errorf("%s: bad trace line %q", s.name, line))
			}
			if n == 0 {
				first = ms
			}
			events = append(events, fmt.Sprintf("{%d,%d,%d,%d}", op, ti, v, ms-first))
			n++
		}
		length = append(length, n)

		data, err = os.ReadFile(filepath.Join(dir, s.name, "values"))
		must(err)
		for _, line := range strings.Split(string(data), "\n") {
			if k, v, ok := strings.Cut(line, "\t"); ok {
				got[s.name+"."+k] = v
			}
		}
	}
	events = append(events, "{0,0,0,0}")

	var names []string
	for n := range tab {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Fprintf(&b, "#define NS %d\n", len(scens))
	for _, n := range names {
		typ := "int"
		if n == "SNAME" {
			typ = "char *"
		}
		// a name "X][24" gives a table with one row per scenario
		if x, ok := strings.CutSuffix(n, "][24"); ok {
			fmt.Fprintf(&b, "static const int %s[][%d] = {%s};\n", x, maxT, strings.Join(tab[n], ",\n "))
			continue
		}
		fmt.Fprintf(&b, "static const %s %s[] = {%s};\n", typ, n, strings.Join(tab[n], ","))
	}
	ints := func(n string, v []int) {
		fmt.Fprintf(&b, "static const int %s[] = {%s};\n", n, strings.Trim(strings.ReplaceAll(fmt.Sprint(v), " ", ","), "[]"))
	}
	ints("OFF", off)
	ints("LEN", length)
	fmt.Fprintf(&b, "static const int EV[][4] = {%s};\n", strings.Join(events, ",\n "))

	data, err := os.ReadFile(expected)
	must(err)
	number := map[string]int{}
	intern := func(s string) int {
		if _, ok := number[s]; !ok {
			number[s] = len(number)
		}
		return number[s]
	}
	var g, w []int
	var on, gs, ws []string
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(line, " = ")
		if !ok {
			must(fmt.Errorf("bad line in %s: %q", expected, line))
		}
		if name, _, _ := strings.Cut(k, "."); !ran[name] {
			continue
		}
		o, ok := got[k]
		if !ok {
			o = "<nothing recorded>"
		}
		g, w = append(g, intern(o)), append(w, intern(v))
		on, gs, ws = append(on, quote(k)), append(gs, quote(o)), append(ws, quote(v))
	}
	fmt.Fprintf(&b, "#define NOBS %d\n", len(g))
	ints("GOT", g)
	ints("WANT", w)
	fmt.Fprintf(&b, "static const char *ONAME[] = {%s};\nstatic const char *GOTS[] = {%s};\nstatic const char *WANTS[] = {%s};\n",
		strings.Join(on, ","), strings.Join(gs, ","), strings.Join(ws, ","))
	must(os.WriteFile(out, []byte(b.String()), 0o644))
}
