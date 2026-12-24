package main

import (
	"regexp"
	"strings"
)

// fieldsOf reads the fields of a struct type in the stub text.
func fieldsOf(text, typ string) (names []string, types map[string]string) {
	types = map[string]string{}
	m := regexp.MustCompile(`(?s)type ` + typ + ` struct \{(.*?)\n\}`).FindStringSubmatch(text)
	for _, l := range strings.Split(strings.TrimSpace(m[1]), "\n") {
		l = strings.TrimSpace(l)
		i := strings.LastIndex(l, " ")
		for _, n := range strings.Split(l[:i], ",") {
			names = append(names, strings.TrimSpace(n))
			types[strings.TrimSpace(n)] = l[i+1:]
		}
	}
	return
}

// localise turns the state struct (a pointer) and the configuration struct
// into plain variables. The meaning is the same; Gobra is much faster on them.
// Start values are parameters V0_f, end values are results V_f.
func localise(fn, stubs, v, vt, c, ct string) string {
	vn, vty := fieldsOf(stubs, vt)
	cn, cty := fieldsOf(stubs, ct)
	acc := regexp.MustCompile(`\bacc\(` + v + `\)`)
	old := regexp.MustCompile(`\bold\(` + v + `\.(\w+)\)`)
	use := regexp.MustCompile(`\b` + v + `\.(\w+)`)
	cfg := regexp.MustCompile(`\b` + c + `\.(\w+)`)
	lines := strings.Split(fn, "\n")
	inBody := false
	for i, l := range lines {
		l = acc.ReplaceAllString(l, "true")
		l = old.ReplaceAllString(l, v+"0_$1")
		if !inBody && strings.HasPrefix(l, "requires") {
			l = use.ReplaceAllString(l, v+"0_$1")
		} else {
			l = use.ReplaceAllString(l, v+"_$1")
		}
		l = cfg.ReplaceAllString(l, c+"_$1")
		if !inBody && strings.HasPrefix(l, "func ") {
			inBody = true
			var ps, rs, init []string
			for _, n := range vn {
				ps = append(ps, v+"0_"+n+" "+vty[n])
				rs = append(rs, v+"_"+n+" "+vty[n])
				init = append(init, v+"_"+n+" = "+v+"0_"+n)
			}
			for _, n := range cn {
				ps = append(ps, c+"_"+n+" "+cty[n])
			}
			l = strings.Replace(l, v+" *"+vt, strings.Join(ps, ", "), 1)
			l = strings.Replace(l, ", "+c+" "+ct, "", 1)
			res := "(" + strings.Join(rs, ", ")
			if strings.Contains(l, "(res error) {") {
				l = strings.Replace(l, "(res error) {", res+", res error) {", 1)
			} else {
				l = strings.TrimSuffix(l, "{") + res + ") {"
			}
			l += "\n\t" + strings.Join(init, "\n\t")
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}
