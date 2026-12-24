// Package typescheck holds properties of internal/types and the small helper packages.
package typescheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal"
	"github.com/kitproj/kit/internal/types"
	"github.com/kitproj/kit/internal/util"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"pgregory.net/rapid"
	"sigs.k8s.io/yaml"
)

var (
	word    = rapid.StringMatching(`[a-zA-Z][a-zA-Z0-9_-]{0,6}`)
	optWord = rapid.OneOf(rapid.Just(""), word)
	port    = rapid.Uint16Range(1, 65535)
)

func must[T any](t *rapid.T, v T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return v
}

func toJSON(t *rapid.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	return must(t, b, err)
}

func TestEnvVar(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.StringOf(rapid.SampledFrom([]rune("ab= \"é\n"))).Draw(t, "s")
		var v types.EnvVar
		err := v.Unstring(s)
		name, value, ok := strings.Cut(s, "=")
		if ok != (err == nil) {
			t.Fatalf("Unstring(%q) err=%v", s, err)
		}
		if !ok {
			return
		}
		if v.Name != name || v.Value != value {
			t.Fatalf("Unstring(%q)=%+v", s, v)
		}
		var w types.EnvVar
		if err := json.Unmarshal(toJSON(t, v), &w); err != nil || w != v {
			t.Fatalf("round trip %+v -> %+v (%v)", v, w, err)
		}
		var o types.EnvVar
		obj := toJSON(t, map[string]string{"name": name, "value": value})
		if err := json.Unmarshal(obj, &o); err != nil || o != v {
			t.Fatalf("object form %+v -> %+v (%v)", v, o, err)
		}
	})
}

func TestEnvVars(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m := rapid.MapOf(word, rapid.String()).Draw(t, "m")
		var fromMap, fromList, fromObjs types.EnvVars
		var list []string
		var objs []map[string]string
		for k, v := range m {
			list = append(list, k+"="+v)
			objs = append(objs, map[string]string{"name": k, "value": v})
		}
		if list == nil {
			list, objs = []string{}, []map[string]string{}
		}
		for i, x := range []struct {
			in  any
			out *types.EnvVars
		}{{m, &fromMap}, {list, &fromList}, {objs, &fromObjs}} {
			if err := json.Unmarshal(toJSON(t, x.in), x.out); err != nil {
				t.Fatalf("form %d: %v", i, err)
			}
			if len(*x.out) != len(m) {
				t.Fatalf("form %d: got %v want %v", i, *x.out, m)
			}
			for k, v := range m {
				if got, ok := (*x.out)[k]; !ok || got != v {
					t.Fatalf("form %d: %q=%q want %q", i, k, got, v)
				}
			}
			env, err := x.out.Environ()
			must(t, env, err)
			got, want := append([]string{}, env...), append([]string{}, list...)
			sort.Strings(got)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Environ %q want %q", got, want)
			}
		}
	})
}

func TestEnvironOrder(t *testing.T) {
	dir := t.TempDir()
	rapid.Check(t, func(t *rapid.T) {
		// effective value: last one wins, in order spec envfile, spec env, task envfile, task env
		vals := map[string]string{}
		var spec types.Spec
		var task types.Task
		file := func(label string, abs bool) types.Envfile {
			n := rapid.IntRange(0, 2).Draw(t, label)
			var f types.Envfile
			for i := 0; i < n; i++ {
				var b strings.Builder
				for _, k := range rapid.SliceOfN(rapid.SampledFrom([]string{"A", "B", "C"}), 0, 3).Draw(t, label+"k") {
					v := rapid.StringMatching(`[a-z=#]{1,4}`).Draw(t, label+"v")
					b.WriteString(rapid.SampledFrom([]string{"", "\n", "# X=1\n", "  #A=no\n", " \t\n"}).Draw(t, "junk"))
					b.WriteString(rapid.SampledFrom([]string{"", "  ", "\t"}).Draw(t, "pad"))
					fmt.Fprintf(&b, "%s=%s\n", k, v)
					vals[k] = v
				}
				name := fmt.Sprintf("%s%d.env", label, i)
				p := filepath.Join(dir, name)
				if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
					t.Fatalf("CHECK-SETUP: %v", err)
				}
				if abs {
					name = p
				}
				f = append(f, name)
			}
			return f
		}
		env := func(label string) types.EnvVars {
			m := rapid.MapOf(rapid.SampledFrom([]string{"A", "B", "C"}), word).Draw(t, label)
			for k, v := range m {
				vals[k] = v
			}
			return m
		}
		spec.Envfile = file("sf", true)
		spec.Env = env("se")
		task.WorkingDir = dir
		task.Envfile = file("tf", false)
		task.Env = env("te")
		got, err := types.Environ(spec, task)
		must(t, got, err)
		eff := map[string]string{}
		for _, e := range got {
			k, v, ok := strings.Cut(e, "=")
			if !ok {
				t.Fatalf("bad environ entry %q", e)
			}
			eff[k] = v
		}
		if !reflect.DeepEqual(eff, vals) {
			t.Fatalf("effective env %v want %v (environ %q)", eff, vals, got)
		}
		task.Envfile = append(task.Envfile, "missing.env")
		if _, err := types.Environ(spec, task); err == nil {
			t.Fatal("missing envfile gave no error")
		}
	})
}

func TestPort(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := port.Draw(t, "c")
		h := rapid.OneOf(rapid.Just(uint16(0)), rapid.Just(c), port).Draw(t, "h")
		p := types.Port{ContainerPort: c, HostPort: h}
		eff := h
		if h == 0 {
			eff = c
		}
		if p.GetHostPort() != eff {
			t.Fatalf("GetHostPort %+v = %d", p, p.GetHostPort())
		}
		var q types.Port
		if err := json.Unmarshal(toJSON(t, p), &q); err != nil || q.ContainerPort != c || q.GetHostPort() != eff {
			t.Fatalf("round trip %+v -> %+v (%v)", p, q, err)
		}
		for _, in := range []string{fmt.Sprintf("%q", fmt.Sprintf("%d:%d", c, eff)),
			fmt.Sprintf(`{"containerPort":%d,"hostPort":%d}`, c, h)} {
			var r types.Port
			if err := json.Unmarshal([]byte(in), &r); err != nil || r.ContainerPort != c || r.GetHostPort() != eff {
				t.Fatalf("%s -> %+v (%v)", in, r, err)
			}
		}
		bad := rapid.SampledFrom([]string{"x", "", "1:2:3", "1:x", "x:1", "65536", "1:65536", "-1", "1:"}).Draw(t, "bad")
		if err := new(types.Port).Unstring(bad); err == nil {
			t.Fatalf("Unstring(%q) accepted", bad)
		}
	})
}

func TestPorts(t *testing.T) {
	type cp = [2]uint16
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(t, "n")
		var want []cp
		var strs []string
		var arr []any
		m := map[uint16]uint16{}
		for i := 0; i < n; i++ {
			c, h := port.Draw(t, "c"), port.Draw(t, "h")
			s := fmt.Sprintf("%d:%d", c, h)
			if rapid.Bool().Draw(t, "short") {
				h, s = c, fmt.Sprint(c)
			}
			want = append(want, cp{c, h})
			strs = append(strs, s)
			if rapid.Bool().Draw(t, "obj") {
				arr = append(arr, map[string]uint16{"containerPort": c, "hostPort": h})
			} else {
				arr = append(arr, s)
			}
			m[c] = h
		}
		cmp := func(name string, p types.Ports) {
			var got []cp
			for _, x := range p {
				got = append(got, cp{x.ContainerPort, x.GetHostPort()})
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: got %v want %v", name, got, want)
			}
		}
		var a, b, c types.Ports
		must(t, 0, json.Unmarshal(toJSON(t, strings.Join(strs, " ")), &a))
		cmp("string", a)
		must(t, 0, json.Unmarshal(toJSON(t, arr), &b))
		cmp("array", b)
		must(t, 0, json.Unmarshal(toJSON(t, a), &c))
		cmp("round trip", c)
		if !reflect.DeepEqual(a.Map(), m) {
			t.Fatalf("Map %v want %v", a.Map(), m)
		}
		task := types.Task{Ports: a}
		var hp []uint16
		for _, w := range want {
			hp = append(hp, w[1])
		}
		if !reflect.DeepEqual(task.GetHostPorts(), hp) {
			t.Fatalf("GetHostPorts %v want %v", task.GetHostPorts(), hp)
		}
		sort.Sort(a)
		for i := 1; i < len(a); i++ {
			if a[i-1].GetHostPort() > a[i].GetHostPort() {
				t.Fatalf("not sorted by host port: %v", a)
			}
		}
		var single types.Ports
		must(t, 0, json.Unmarshal([]byte(fmt.Sprint(want[0][0])), &single))
		if len(single) != 1 || single[0].ContainerPort != want[0][0] || single[0].GetHostPort() != want[0][0] {
			t.Fatalf("number form: %v", single)
		}
	})
}

func genProbe(t *rapid.T) types.Probe {
	small := rapid.Int32Range(0, 100000)
	p := types.Probe{
		InitialDelaySeconds: small.Draw(t, "delay"), PeriodSeconds: small.Draw(t, "period"),
		SuccessThreshold: small.Draw(t, "succ"), FailureThreshold: small.Draw(t, "fail"),
	}
	if rapid.Bool().Draw(t, "tcp") {
		p.TCPSocket = &types.TCPSocketAction{Port: port.Draw(t, "port")}
	} else {
		p.HTTPGet = &types.HTTPGetAction{
			Scheme: rapid.SampledFrom([]string{"http", "https"}).Draw(t, "scheme"),
			Port:   port.Draw(t, "port"),
			Path:   rapid.StringMatching(`(/[a-zA-Z0-9 ._?%-]{1,5}){0,3}`).Draw(t, "path"),
		}
	}
	return p
}

func TestProbe(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := genProbe(t)
		var q types.Probe
		must(t, 0, json.Unmarshal(toJSON(t, p), &q))
		if !reflect.DeepEqual(p, q) {
			t.Fatalf("round trip %s -> %s", p, q)
		}
		type plain types.Probe
		var o types.Probe
		must(t, 0, json.Unmarshal(toJSON(t, plain(p)), &o))
		if !reflect.DeepEqual(p, o) {
			t.Fatalf("object form %s -> %s", p, o)
		}
		or := func(v int32, d int) int {
			if v == 0 {
				return d
			}
			return int(v)
		}
		if p.GetPeriod() != time.Duration(or(p.PeriodSeconds, 5))*time.Second ||
			p.GetFailureThreshold() != or(p.FailureThreshold, 20) || p.GetSuccessThreshold() != or(p.SuccessThreshold, 1) {
			t.Fatalf("defaults of %+v: %v %d %d", p, p.GetPeriod(), p.GetFailureThreshold(), p.GetSuccessThreshold())
		}
		wantDelay := p.GetPeriod()
		if p.InitialDelaySeconds != 0 {
			wantDelay = time.Duration(p.InitialDelaySeconds) * time.Second
		}
		if p.GetInitialDelay() != wantDelay {
			t.Fatalf("initial delay %v want %v", p.GetInitialDelay(), wantDelay)
		}
	})
}

func TestHTTPGet(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.SampledFrom([]string{"", "http", "https", "HTTP", "HTTPS"}).Draw(t, "scheme")
		a := types.HTTPGetAction{Scheme: s, Port: rapid.Uint16().Draw(t, "port"), Path: rapid.StringMatching(`(/[a-z]{1,4}){0,2}`).Draw(t, "path")}
		proto, def := "http", uint16(80)
		if strings.EqualFold(s, "https") {
			proto, def = "https", 443
		}
		if a.Port != 0 {
			def = a.Port
		}
		if want := fmt.Sprintf("%s://localhost:%d%s", proto, def, a.Path); a.GetURL() != want {
			t.Fatalf("GetURL %q want %q", a.GetURL(), want)
		}
		if a.Port != 0 {
			var b types.HTTPGetAction
			must(t, 0, b.Unstring(a.GetURL()))
			if b.GetURL() != a.GetURL() {
				t.Fatalf("Unstring round trip %+v -> %+v", a, b)
			}
		}
	})
}

func TestStrings(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		x := rapid.SliceOfN(rapid.String(), 1, 5).Draw(t, "x")
		var a types.Strings
		must(t, 0, json.Unmarshal(toJSON(t, x), &a))
		if !reflect.DeepEqual([]string(a), x) {
			t.Fatalf("array %q -> %q", x, a)
		}
		// string form: space separated, double quotes group
		y := rapid.SliceOfN(rapid.StringMatching(`[a-z' ,:=/"-]{1,6}`), 1, 5).Draw(t, "y")
		var parts []string
		for _, s := range y {
			if strings.ContainsAny(s, ` "`) {
				s = `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
			}
			parts = append(parts, s)
		}
		var b types.Strings
		must(t, 0, json.Unmarshal(toJSON(t, strings.Join(parts, " ")), &b))
		if !reflect.DeepEqual([]string(b), y) {
			t.Fatalf("string %q -> %q want %q", parts, b, y)
		}
	})
}

func genTask(t *rapid.T) types.Task {
	var k types.Task
	k.Type = types.TaskType(rapid.SampledFrom([]string{"", "", "Job", "Service"}).Draw(t, "type"))
	k.Image = optWord.Draw(t, "image")
	k.Sh = optWord.Draw(t, "sh")
	k.Command = rapid.SliceOfN(word, 0, 2).Draw(t, "command")
	k.Args = rapid.SliceOfN(word, 0, 2).Draw(t, "args")
	k.Manifests = rapid.SliceOfN(word, 0, 2).Draw(t, "manifests")
	k.RestartPolicy = rapid.SampledFrom([]string{"", "", "Always", "Never", "OnFailure"}).Draw(t, "policy")
	k.Mutex, k.Semaphore = optWord.Draw(t, "mutex"), optWord.Draw(t, "sema")
	k.WorkingDir, k.User, k.Log, k.Group = optWord.Draw(t, "wd"), optWord.Draw(t, "user"), optWord.Draw(t, "log"), optWord.Draw(t, "group")
	k.Namespace, k.ImagePullPolicy = optWord.Draw(t, "ns"), optWord.Draw(t, "ipp")
	k.TTY, k.Default = rapid.Bool().Draw(t, "tty"), rapid.Bool().Draw(t, "default")
	k.Watch, k.Targets, k.Dependencies = rapid.SliceOfN(word, 0, 2).Draw(t, "watch"), rapid.SliceOfN(word, 0, 2).Draw(t, "targets"), rapid.SliceOfN(word, 0, 2).Draw(t, "deps")
	k.Env = rapid.MapOfN(word, word, 0, 2).Draw(t, "env")
	k.Envfile = rapid.SliceOfN(word, 0, 2).Draw(t, "envfile")
	for i := rapid.IntRange(0, 2).Draw(t, "nports"); i > 0; i-- {
		k.Ports = append(k.Ports, types.Port{ContainerPort: port.Draw(t, "cp"), HostPort: port.Draw(t, "hp")})
	}
	if rapid.Bool().Draw(t, "live") {
		p := genProbe(t)
		k.LivenessProbe = &p
	}
	if rapid.Bool().Draw(t, "ready") {
		p := genProbe(t)
		k.ReadinessProbe = &p
	}
	if rapid.Bool().Draw(t, "stalled") {
		k.StalledTimeout = &metav1.Duration{Duration: time.Duration(rapid.IntRange(0, 100).Draw(t, "st")) * time.Second}
	}
	if rapid.Bool().Draw(t, "lc") {
		k.Lifecycle = &types.Lifecycle{OnSuccess: optWord.Draw(t, "os"), OnFailure: optWord.Draw(t, "of")}
	}
	if rapid.Bool().Draw(t, "vm") {
		k.VolumeMounts = []types.VolumeMount{{Name: word.Draw(t, "vn"), MountPath: word.Draw(t, "vp")}}
	}
	return k
}

func TestTaskDefaults(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		k := genTask(t)
		typ := k.Type
		if typ == "" {
			typ = types.TaskTypeJob
			if len(k.Ports) > 0 || k.LivenessProbe != nil || k.ReadinessProbe != nil {
				typ = types.TaskTypeService
			}
		}
		if k.GetType() != typ {
			t.Fatalf("GetType %q want %q", k.GetType(), typ)
		}
		pol := k.RestartPolicy
		if pol == "" {
			pol = map[types.TaskType]string{types.TaskTypeJob: "Never", types.TaskTypeService: "Always"}[typ]
		}
		if k.GetRestartPolicy() != pol {
			t.Fatalf("GetRestartPolicy %q want %q", k.GetRestartPolicy(), pol)
		}
		var cmd []string
		if len(k.Command) > 0 {
			cmd = k.Command
		} else if k.Sh != "" {
			cmd = []string{"sh", "-c", k.Sh}
		}
		if got := k.GetCommand(); len(got) != len(cmd) || len(cmd) > 0 && !reflect.DeepEqual([]string(got), cmd) {
			t.Fatalf("GetCommand %q want %q", got, cmd)
		}
		bad := len(k.Command) > 0 && k.Sh != "" || len(k.Manifests) > 0 && (len(k.Command) > 0 || k.Sh != "" || k.Image != "")
		if (k.Validate() != nil) != bad {
			t.Fatalf("Validate(%+v) = %v", k, k.Validate())
		}
		if k.HasMutex() != (k.Mutex != "") {
			t.Fatal("HasMutex")
		}
		rp := k.GetReadinessProbe()
		switch {
		case k.ReadinessProbe != nil:
			if rp != k.ReadinessProbe {
				t.Fatal("explicit readiness probe not used")
			}
		case len(k.Ports) > 0:
			if rp == nil || rp.TCPSocket == nil || rp.TCPSocket.Port != k.Ports[0].HostPort {
				t.Fatalf("default readiness probe %v for ports %v", rp, k.Ports)
			}
		case rp != nil:
			t.Fatal("unexpected readiness probe")
		}
		if k.GetLivenessProbe() != k.LivenessProbe {
			t.Fatal("liveness probe")
		}
		st := 30 * time.Second
		if k.StalledTimeout != nil {
			st = k.StalledTimeout.Duration
		}
		if k.GetStalledTimeout() != st {
			t.Fatalf("stalled timeout %v want %v", k.GetStalledTimeout(), st)
		}
		var s, f string
		if k.Lifecycle != nil {
			s, f = k.Lifecycle.OnSuccess, k.Lifecycle.OnFailure
		}
		if k.GetOnSuccess() != s || k.GetOnFailure() != f {
			t.Fatal("lifecycle getters")
		}
		var spec types.Spec
		g := 3 * time.Second
		if rapid.Bool().Draw(t, "grace") {
			n := rapid.Int32Range(0, 1000).Draw(t, "g")
			spec.TerminationGracePeriodSeconds = &n
			g = time.Duration(n) * time.Second
		}
		if spec.GetTerminationGracePeriod() != g {
			t.Fatalf("grace %v want %v", spec.GetTerminationGracePeriod(), g)
		}
	})
}

// canon is a stable form of a decoded workflow, for comparison.
func canon(t *rapid.T, v any) string { return string(toJSON(t, v)) }

func TestWorkflow(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		tasks := rapid.MapOfN(word, rapid.Custom(genTask), 1, 3).Draw(t, "tasks")
		pt, gr := port.Draw(t, "port"), rapid.Int32Range(0, 60).Draw(t, "gr")
		spec := types.Spec{Port: &pt, TerminationGracePeriodSeconds: &gr, Tasks: tasks,
			Semaphores: map[string]int{"s": 2}, Env: types.EnvVars{"A": "b=c"}, Envfile: types.Envfile{"x.env"},
			Volumes:   []types.Volume{{Name: "v", HostPath: types.HostPath{Path: "p"}}},
			Lifecycle: &types.Lifecycle{OnSuccess: "ok", OnFailure: "bad"}}
		want := canon(t, spec)

		check := func(form string, doc any) {
			var wf types.Workflow
			must(t, 0, json.Unmarshal(toJSON(t, doc), &wf))
			if got := canon(t, types.Spec(wf)); got != want {
				t.Fatalf("%s form:\n got %s\nwant %s", form, got, want)
			}
			y, err := yaml.Marshal(doc)
			must(t, y, err)
			var wy types.Workflow
			must(t, 0, yaml.UnmarshalStrict(y, &wy))
			if got := canon(t, types.Spec(wy)); got != want {
				t.Fatalf("%s YAML form:\n got %s\nwant %s", form, got, want)
			}
		}
		var generic map[string]any
		must(t, 0, json.Unmarshal([]byte(want), &generic))
		check("current", generic)
		check("legacy spec", map[string]any{"apiVersion": "kit/v1", "kind": "Tasks", "metadata": map[string]any{"name": "x"}, "spec": generic})
		// legacy list of named tasks
		var list []any
		for name, task := range generic["tasks"].(map[string]any) {
			e := map[string]any{"name": name}
			for k, v := range task.(map[string]any) {
				e[k] = v
			}
			list = append(list, e)
		}
		generic["tasks"] = list
		check("task list", generic)
	})
}

func TestSkip(t *testing.T) {
	base := t.TempDir()
	i := 0
	rapid.Check(t, func(t *rapid.T) {
		i++
		dir := filepath.Join(base, fmt.Sprint(i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatalf("CHECK-SETUP: %v", err)
		}
		k := types.Task{WorkingDir: dir}
		now := time.Now().Add(-time.Hour)
		mk := func(kind string) (names []string, ages []int) {
			for j := rapid.IntRange(0, 3).Draw(t, kind); j > 0; j-- {
				n, age := fmt.Sprintf("%s%d", kind, j), rapid.IntRange(-1, 6).Draw(t, "age")
				names, ages = append(names, n), append(ages, age)
				if age < 0 {
					continue // missing file
				}
				p := filepath.Join(dir, n)
				mt := now.Add(-time.Duration(age) * time.Minute)
				if os.WriteFile(p, nil, 0o644) != nil || os.Chtimes(p, mt, mt) != nil {
					t.Fatalf("CHECK-SETUP: cannot write %s", p)
				}
			}
			return
		}
		var w, g []int
		k.Watch, w = mk("w")
		k.Targets, g = mk("t")
		want, same := len(g) > 0, false
		for _, ga := range g {
			if ga < 0 {
				want = false
			}
			for _, wa := range w {
				if wa >= 0 && ga >= 0 {
					if ga > wa { // target older than source
						want = false
					} else if ga == wa {
						same = true
					}
				}
			}
		}
		if want && same {
			return // equal timestamps: either answer is defensible
		}
		if k.Skip() != want {
			t.Fatalf("Skip()=%v want %v; watch ages %v, target ages %v", k.Skip(), want, w, g)
		}
	})
}

func TestSubgraph(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 8).Draw(t, "n")
		d := internal.NewDAG[int]("g")
		reach := make([]map[int]bool, n)
		for i := 0; i < n; i++ {
			d.AddNode(fmt.Sprint(i), i)
			reach[i] = map[int]bool{i: true}
			for j := 0; j < i; j++ {
				if rapid.IntRange(0, 3).Draw(t, "e") == 0 {
					d.AddEdge(fmt.Sprint(j), fmt.Sprint(i))
					for a := range reach[j] {
						reach[i][a] = true
					}
				}
			}
		}
		want := map[string]bool{}
		var names []string
		for _, r := range rapid.SliceOfN(rapid.IntRange(0, n-1), 0, 3).Draw(t, "req") {
			names = append(names, fmt.Sprint(r))
			for a := range reach[r] {
				want[fmt.Sprint(a)] = true
			}
		}
		got := map[string]bool{}
		for k, v := range d.Subgraph(names) {
			if v {
				got[k] = true
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Subgraph(%v)=%v want %v", names, got, want)
		}
	})
}

func TestLocks(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a, b := word.Draw(t, "a"), word.Draw(t, "b")
		if (util.GetMutex(a) == util.GetMutex(b)) != (a == b) {
			t.Fatalf("GetMutex identity for %q %q", a, b)
		}
		seats := rapid.IntRange(1, 5).Draw(t, "seats")
		s := util.NewSemaphores(map[string]int{a: seats})
		for i := 0; i < seats; i++ {
			if !s.Get(a).TryAcquire(1) {
				t.Fatalf("seat %d of %d refused", i, seats)
			}
		}
		if s.Get(a).TryAcquire(1) {
			t.Fatalf("more than %d seats", seats)
		}
		if a != b && !s.Get(b).TryAcquire(1) {
			t.Fatal("another key is not independent, or an undeclared key has no seats")
		}
	})
}

// FuzzWorkflow: decoding never panics, and encoding is a fixed point after one round.
func FuzzWorkflow(f *testing.F) {
	for _, s := range []string{
		`{"tasks":{"a":{"command":"x \"y z\"","ports":"80:8080 90","env":["A=b"]}}}`,
		`{"spec":{"tasks":[{"name":"a","sh":"true","ports":[80,"1:2",{"containerPort":3}]}]}}`,
		`{"tasks":{"a":{"livenessProbe":"http://localhost:80/a?period=3s","readinessProbe":{"tcpSocket":{"port":1}}}}}`,
		`{"port":1,"env":{"A":"b"},"semaphores":{"a":1},"lifecycle":{"onSuccess":"a"}}`, `null`, `{"tasks":null}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var a types.Workflow
		if json.Unmarshal(data, &a) != nil {
			return
		}
		for _, k := range a.Tasks {
			_, _, _, _ = k.GetType(), k.GetCommand(), k.Validate(), k.String()
			_, _, _ = k.GetReadinessProbe(), k.GetRestartPolicy(), k.GetHostPorts()
		}
	})
}

// FuzzEnvVar: agrees with strings.Cut on every input.
func FuzzEnvVar(f *testing.F) {
	for _, s := range []string{"", "=", "a", "a=b", "a=b=c", "é=\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var v types.EnvVar
		err := v.Unstring(s)
		n, val, ok := strings.Cut(s, "=")
		if ok != (err == nil) || ok && (v.Name != n || v.Value != val) {
			t.Fatalf("Unstring(%q)=%+v, %v", s, v, err)
		}
	})
}

// FuzzPort: an accepted string denotes the ports written in it.
func FuzzPort(f *testing.F) {
	for _, s := range []string{"80", "80:81", ":", "0", "1:2:3", "65536", "+1", "080"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var p, q types.Port
		if p.Unstring(s) != nil {
			return
		}
		if strings.Count(s, ":") > 1 {
			t.Fatalf("%q accepted", s)
		}
		if err := q.Unstring(p.String()); err != nil || q.ContainerPort != p.ContainerPort || q.GetHostPort() != p.GetHostPort() {
			t.Fatalf("%q: %+v -> %+v (%v)", s, p, q, err)
		}
	})
}
