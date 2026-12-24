package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kitproj/kit/internal"
	"github.com/kitproj/kit/internal/proc"
	"github.com/kitproj/kit/internal/types"
	"sigs.k8s.io/yaml"
)

type tableData struct {
	Obs  map[string]string
	Rows map[string][]string
}

var (
	obsMu sync.Mutex
	data  = tableData{map[string]string{}, map[string][]string{}}
)

func o(k string, v ...any) {
	obsMu.Lock()
	defer obsMu.Unlock()
	s := make([]string, len(v))
	for i, x := range v {
		s[i] = fmt.Sprint(x)
	}
	data.Obs[k] = strings.Join(s, " | ")
}

func row(k, f string, a ...any) { data.Rows[k] = append(data.Rows[k], fmt.Sprintf(f, a...)) }

func tlaBool(b bool) string { return strings.ToUpper(fmt.Sprint(b)) }

func ok(err error) string {
	if err != nil {
		return "err"
	}
	return "ok"
}

func tables(out string) {
	graphs()
	splits()
	kinds()
	skips()
	valids()
	parsing()
	hosts()
	logs()
	docker()
	kube()
	b, err := json.Marshal(data)
	if err != nil {
		os.Exit(2)
	}
	if err := os.WriteFile(out, b, 0644); err != nil {
		os.Exit(2)
	}
}

// graphs runs every directed graph of three no-op tasks and records whether kit refuses it.
func graphs() {
	for mask := 0; mask < 512; mask++ {
		wf := &types.Workflow{Tasks: types.Tasks{}}
		var edges []string
		for i := 0; i < 3; i++ {
			t := types.Task{}
			for j := 0; j < 3; j++ {
				if mask>>(3*i+j)&1 == 1 {
					t.Dependencies = append(t.Dependencies, fmt.Sprintf("n%d", j))
					edges = append(edges, fmt.Sprintf("<<%d,%d>>", j, i))
				}
			}
			wf.Tasks[fmt.Sprintf("n%d", i)] = t
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			for {
				err := internal.RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"n0"}, nil)
				if err == nil || !strings.Contains(err.Error(), "too many open files") {
					done <- err
					return
				}
				time.Sleep(200 * time.Millisecond)
			}
		}()
		res := "hang"
		select {
		case err := <-done:
			res = ok(err)
		case <-time.After(20 * time.Second):
		}
		cancel()
		row("Graphs", "<<{%s}, %s>>", strings.Join(edges, ","), str(res))
		if res == "hang" {
			return
		}
	}
}

func splits() {
	words := []string{""}
	for i := 0; i < len(words); i++ {
		w := words[i]
		if len(w) < 4 {
			words = append(words, w+"a", w+"=", w+"b")
		}
		q := []string{}
		for _, c := range w {
			q = append(q, str(string(c)))
		}
		v := types.EnvVar{}
		if v.Unstring(w) != nil {
			row("Splits", "<<<<%s>>, -1, TRUE>>", strings.Join(q, ","))
		} else {
			row("Splits", "<<<<%s>>, %d, %s>>", strings.Join(q, ","), len(v.Name), tlaBool(v.Name+"="+v.Value == w))
		}
	}
}

func kinds() {
	for _, ty := range []string{"", "Job", "Service"} {
		for m := 0; m < 8; m++ {
			for _, p := range []string{"", "Never", "Always", "OnFailure"} {
				t := types.Task{Type: types.TaskType(ty), RestartPolicy: p}
				if m&1 != 0 {
					t.Ports = types.Ports{{ContainerPort: 80, HostPort: 8080}, {ContainerPort: 81}}
				}
				if m&2 != 0 {
					t.LivenessProbe = &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 1}}
				}
				if m&4 != 0 {
					t.ReadinessProbe = &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 2}}
				}
				rp := 0
				if x := t.GetReadinessProbe(); x != nil && x.TCPSocket != nil {
					rp = int(x.TCPSocket.Port)
				}
				row("Kinds", "[type |-> %s, ports |-> %s, live |-> %s, ready |-> %s, policy |-> %s, gotType |-> %s, gotPolicy |-> %s, gotReady |-> %d, gotLive |-> %s]",
					str(ty), tlaBool(m&1 != 0), tlaBool(m&2 != 0), tlaBool(m&4 != 0), str(p), str(string(t.GetType())), str(t.GetRestartPolicy()), rp, tlaBool(t.GetLivenessProbe() != nil))
			}
		}
	}
}

// skips: two watched files and two targets; each is not listed (0), missing (1), or has age 2 (old) or 3 (new).
func skips() {
	base := time.Now().Add(-time.Hour)
	for c := 0; c < 256; c++ {
		d := filepath.Join("skips", fmt.Sprint(c))
		t := types.Task{WorkingDir: d}
		st := []int{c & 3, c >> 2 & 3, c >> 4 & 3, c >> 6 & 3}
		for i, s := range st {
			f := fmt.Sprintf("f%d", i)
			if s >= 2 {
				write(filepath.Join(d, f), "x")
				tm := base.Add(time.Duration(s) * time.Minute)
				if err := os.Chtimes(filepath.Join(d, f), tm, tm); err != nil {
					os.Exit(2)
				}
			}
			if s > 0 && i < 2 {
				t.Watch = append(t.Watch, f)
			}
			if s > 0 && i >= 2 {
				t.Targets = append(t.Targets, f)
			}
		}
		row("Skips", "<<%d,%d,%d,%d,%s>>", st[0], st[1], st[2], st[3], tlaBool(t.Skip()))
	}
}

func valids() {
	for m := 0; m < 16; m++ {
		t := types.Task{}
		if m&1 != 0 {
			t.Command = types.Strings{"x"}
		}
		if m&2 != 0 {
			t.Sh = "x"
		}
		if m&4 != 0 {
			t.Image = "x"
		}
		if m&8 != 0 {
			t.Manifests = types.Strings{"x"}
		}
		row("Valids", "<<%s,%s,%s,%s,%s>>", tlaBool(m&1 != 0), tlaBool(m&2 != 0), tlaBool(m&4 != 0), tlaBool(m&8 != 0), tlaBool(t.Validate() == nil))
	}
}

func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "err"
	}
	return string(b)
}

func parsing() {
	for _, s := range []string{`"80"`, `"80:8080"`, `"80:80"`, `{"containerPort":1,"hostPort":2}`, `{"containerPort":1}`, `"x"`, `"80:x"`, `"x:80"`, `"1:2:3"`, `"70000"`, `"65535"`, `""`} {
		p := types.Port{}
		err := json.Unmarshal([]byte(s), &p)
		if err != nil {
			o("port "+s, "err")
		} else {
			o("port "+s, p.ContainerPort, p.HostPort, p.GetHostPort(), p.String(), js(p))
		}
	}
	for _, s := range []string{`80`, `"80"`, `"80 81:90"`, `["80","81:90"]`, `[{"containerPort":5}]`, `"80 x"`} {
		p := types.Ports{}
		err := json.Unmarshal([]byte(s), &p)
		if err != nil {
			o("ports "+s, "err")
			continue
		}
		t := types.Task{Ports: p}
		o("ports "+s, p.Map(), js(p), t.GetHostPorts())
	}
	for _, s := range []string{`"a b"`, `"a \"b c\" d"`, `["a","b c"]`, `"a"`, `[]`, `{}`, `"a 'b c'"`} {
		var p types.Strings
		err := json.Unmarshal([]byte(s), &p)
		o("strings "+s, ok(err), len(p), strings.Join(p, "/"), p.String())
	}
	for _, s := range []string{`{"A":"1"}`, `["A=1","B=x=y"]`, `[{"name":"A","value":"1"},"B="]`, `["A"]`, `{}`, `[]`} {
		var p types.EnvVars
		err := json.Unmarshal([]byte(s), &p)
		if err != nil {
			o("env "+s, "err")
			continue
		}
		e, err := p.Environ()
		sort.Strings(e)
		o("env "+s, ok(err), strings.Join(e, ","))
	}
	o("envvar json", js(types.EnvVar{Name: "A", Value: "b=c"}))
	for _, s := range []string{`"tcp://localhost:80"`, `"http://localhost:8080/x"`, `"https://localhost/y?period=2s"`, `"http://localhost:1/z?initialDelay=1m&period=3s&successThreshold=4&failureThreshold=5"`,
		`{"tcpSocket":{"port":9},"initialDelaySeconds":7}`, `{"httpGet":{"port":9,"path":"/p","scheme":"HTTPS"},"periodSeconds":6,"successThreshold":2,"failureThreshold":3}`, `{"httpGet":{"path":"/q"}}`, `"http://%zz"`} {
		p := types.Probe{}
		if err := json.Unmarshal([]byte(s), &p); err != nil {
			o("probe "+s, "err")
			continue
		}
		x := ""
		if p.TCPSocket != nil {
			x = fmt.Sprint("tcp ", p.TCPSocket.Port)
		}
		if p.HTTPGet != nil {
			x += "http " + p.HTTPGet.GetURL()
		}
		o("probe "+s, x, p.GetInitialDelay(), p.GetPeriod(), p.GetSuccessThreshold(), p.GetFailureThreshold(), js(p))
	}
	for k, s := range map[string]string{
		"new":    "port: 99\nterminationGracePeriodSeconds: 7\nsemaphores: {m: 3}\nenv: {A: b}\nvolumes: [{name: v, hostPath: {path: p}}]\nlifecycle: {onSuccess: x, onFailure: yy}\ntasks: {a: {sh: x, stalledTimeout: 5s, dependencies: b c, default: true, group: g, log: l, lifecycle: {onSuccess: p, onFailure: q}}, b: {command: x y, args: z}, c: {args: only}, d: {}, e: {image: im}}",
		"list":   "tasks: [{name: a, sh: x}, {name: b, dependencies: [a]}]",
		"legacy": "apiVersion: kit/v1\nkind: Tasks\nmetadata: {name: nn}\nspec: {terminationGracePeriodSeconds: 0, tasks: [{name: a, ports: '1:2'}]}",
	} {
		wf := types.Workflow{}
		if err := yaml.Unmarshal([]byte(s), &wf); err != nil {
			fmt.Fprintln(os.Stderr, k, err)
			o("workflow "+k, "err")
			continue
		}
		sp := types.Spec(wf)
		o("workflow "+k, sp.GetTerminationGracePeriod(), sp.Lifecycle.GetOnSuccess(), sp.Lifecycle.GetOnFailure(), sp.Env["A"], sp.Semaphores["m"], sp.Port != nil && *sp.Port == 99, len(sp.Volumes) == 1 && sp.Volumes[0].HostPath.Path == "p", len(sp.Tasks))
		for n, t := range sp.Tasks {
			o("workflow "+k+" "+n, t.GetStalledTimeout(), strings.Join(t.Dependencies, "/"), t.Default, t.Group, t.Log, t.GetOnSuccess(), t.GetOnFailure(), strings.Join(t.GetCommand(), "/"), strings.Join(t.Args, "/"), t.String(), t.HasMutex())
		}
	}
	var nilTask *types.Task
	o("nil task", nilTask.GetLivenessProbe() == nil, nilTask.GetReadinessProbe() == nil, nilTask.HasMutex(), (&types.Task{Mutex: "m"}).HasMutex())
}

func runProc(name string, t types.Task, spec types.Spec) (string, string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var a, b bytes.Buffer
	err := proc.New(name, t, log.New(io.Discard, "", 0), spec).Run(ctx, &a, &b)
	fmt.Fprintln(os.Stderr, name, err)
	return ok(err), a.String(), b.String()
}

func hosts() {
	zero := int32(0)
	os.Setenv("VB_P", "process")
	os.Setenv("VB_S", "process")
	os.Setenv("VB_T", "process")
	write("spec.env", "# comment\n\n  VB_SF=specfile  \nVB_S2=file\nVB_T2=specfile\n")
	write("wd/task.env", "VB_TF=a=b\n#VB_NO=1\nVB_T3=file\n")
	spec := types.Spec{TerminationGracePeriodSeconds: &zero, Env: types.EnvVars{"VB_S": "spec", "VB_T": "spec", "VB_S2": "spec"}, Envfile: types.Envfile{"spec.env"}}
	t := types.Task{WorkingDir: "wd", Env: types.EnvVars{"VB_T": "task", "VB_T3": "task"}, Envfile: types.Envfile{"task.env"},
		Sh: `echo "$VB_P,$VB_S,$VB_T,$VB_SF,$VB_S2,$VB_T2,$VB_TF,$VB_T3,$VB_NO"; basename "$(pwd)"; echo err >&2`}
	r, a, b := runProc("x", t, spec)
	o("host env", r, a, b)
	r, a, _ = runProc("x", types.Task{Command: types.Strings{"echo", "one"}, Args: types.Strings{"two words", "3"}}, spec)
	o("host args", r, a)
	r, a, _ = runProc("x", types.Task{Sh: "echo out; exit 7"}, spec)
	o("host exit", r, a)
	r, _, _ = runProc("x", types.Task{Command: types.Strings{"./no-such-command"}}, spec)
	o("host missing", r)
	r, _, _ = runProc("x", types.Task{Sh: "true", Envfile: types.Envfile{"nosuch.env"}}, spec)
	o("host envfile missing", r)
	r, a, _ = runProc("x", types.Task{}, spec)
	o("noop", r, a)
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }

func logs() {
	b := &syncBuf{}
	r := startLog(`
tasks:
  aa: {sh: "printf par; sleep 0.4; echo tial; echo to-stderr >&2"}
  bb: {log: custom.log, sh: "echo to-file"}
`, 0, []string{"aa", "bb"}, nil, b)
	res := "hang"
	select {
	case err := <-r.done:
		res = ok(err)
	case <-time.After(30 * time.Second):
	}
	x, _ := os.ReadFile("logs/aa.log")
	y, _ := os.ReadFile("custom.log")
	b.mu.Lock()
	s := b.b.String()
	b.mu.Unlock()
	named := false
	for _, l := range strings.Split(s, "\n") {
		named = named || strings.Contains(l, "partial") && strings.Contains(l, "aa")
	}
	o("logs", res, strings.Contains(string(x), "partial\n") && strings.Contains(string(x), "to-stderr\n"), string(y), named, strings.Contains(s, "to-stderr"), strings.Contains(s, "to-file"))
}

// ---- a docker daemon that only records

type fakeDocker struct {
	mu       sync.Mutex
	calls    []string
	created  map[string]any
	existing []map[string]any
	exit     int
	block    bool
	stopped  chan struct{}
	once     sync.Once
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if strings.HasPrefix(p, "/v1.") {
		p = p[strings.Index(p[1:], "/")+1:]
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	call := func(s string) { f.calls = append(f.calls, s) }
	w.Header().Set("Api-Version", "1.41")
	w.Header().Set("Content-Type", "application/json")
	switch {
	case p == "/_ping":
	case p == "/info":
		fmt.Fprint(w, `{}`)
	case p == "/containers/json":
		if f.existing == nil {
			fmt.Fprint(w, "[]")
			return
		}
		_ = json.NewEncoder(w).Encode(f.existing)
	case p == "/images/create":
		call("pull " + r.URL.Query().Get("fromImage") + ":" + r.URL.Query().Get("tag"))
	case p == "/build":
		call("build " + r.URL.Query().Get("t") + " " + r.URL.Query().Get("dockerfile"))
		_, _ = io.Copy(io.Discard, r.Body)
	case p == "/containers/create":
		call("create " + r.URL.Query().Get("name"))
		if len(f.existing) > 0 {
			w.WriteHeader(409)
			fmt.Fprint(w, `{"message":"conflict"}`)
			return
		}
		f.created = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&f.created)
		f.existing = []map[string]any{{"Id": "other", "Names": []string{"/zz"}, "Labels": map[string]string{}}, {"Id": "id1", "Names": []string{"/" + r.URL.Query().Get("name")}, "Labels": f.created["Labels"]}}
		w.WriteHeader(201)
		fmt.Fprint(w, `{"Id":"id1"}`)
	case strings.HasSuffix(p, "/start"):
		call("start " + strings.Split(p, "/")[2])
		w.WriteHeader(204)
	case strings.HasSuffix(p, "/logs"):
		w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
		for i, s := range []string{"to-out\n", "to-err\n"} {
			h := make([]byte, 8)
			h[0] = byte(i + 1)
			binary.BigEndian.PutUint32(h[4:], uint32(len(s)))
			_, _ = w.Write(append(h, s...))
		}
		w.(http.Flusher).Flush()
		if f.block {
			f.mu.Unlock()
			select {
			case <-f.stopped:
			case <-time.After(20 * time.Second):
			case <-r.Context().Done():
			}
			f.mu.Lock()
		}
	case strings.HasSuffix(p, "/wait"):
		fmt.Fprintf(w, `{"StatusCode":%d}`, f.exit)
	case strings.HasSuffix(p, "/stop"):
		call("stop " + strings.Split(p, "/")[2] + " t=" + r.URL.Query().Get("t"))
		f.once.Do(func() { close(f.stopped) })
		w.WriteHeader(204)
	case r.Method == "DELETE":
		call("remove " + strings.Split(p, "/")[2] + " force=" + r.URL.Query().Get("force"))
		f.existing = nil
		w.WriteHeader(204)
	default:
		call("unexpected " + r.Method)
		w.WriteHeader(500)
	}
}

func (f *fakeDocker) take() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := strings.Join(f.calls, ", ")
	f.calls = nil
	return s
}

func docker() {
	f := &fakeDocker{stopped: make(chan struct{})}
	srv := httptest.NewServer(f)
	os.Setenv("DOCKER_HOST", "tcp://"+srv.Listener.Addr().String())
	grace := int32(9)
	pwd, _ := os.Getwd()
	spec := types.Spec{TerminationGracePeriodSeconds: &grace, Env: types.EnvVars{"S": "1"}, Volumes: []types.Volume{{Name: "v", HostPath: types.HostPath{Path: "vol"}}, {Name: "unused", HostPath: types.HostPath{Path: "u"}}}}
	t := types.Task{Image: "example.com/im:3", ImagePullPolicy: "Never", Sh: "x", Args: types.Strings{"p", "q"}, User: "me", WorkingDir: "", TTY: true, Env: types.EnvVars{"T": "2"},
		Ports: types.Ports{{ContainerPort: 80, HostPort: 8080}, {ContainerPort: 81}}, VolumeMounts: []types.VolumeMount{{Name: "v", MountPath: "/mnt"}}}
	// the fake drops the goroutines' late stop calls: give each run its own context end
	do := func(name string, t types.Task) string {
		ctx, cancel := context.WithCancel(context.Background())
		var a, b bytes.Buffer
		err := proc.New(name, t, log.New(io.Discard, "", 0), spec).Run(ctx, &a, &b)
		s := ok(err) + " | " + a.String() + " | " + b.String() + " | " + f.take()
		cancel()
		for i := 0; i < 1000; i++ {
			time.Sleep(10 * time.Millisecond)
			if c := f.take(); c != "" {
				return s + " | " + c
			}
		}
		return s + " | no stop"
	}
	o("docker new", do("cc", t))
	c := f.created
	hc, _ := c["HostConfig"].(map[string]any)
	o("docker config", js(c["Hostname"]), js(c["Tty"]), js(c["Env"]), js(c["Cmd"]), js(c["Entrypoint"]), js(c["Image"]), js(c["User"]), js(c["ExposedPorts"]), js(hc["PortBindings"]), strings.ReplaceAll(js(hc["Binds"]), pwd, "PWD"))
	o("docker same", do("cc", t))
	t.Args = types.Strings{"changed"}
	f.exit = 3
	o("docker changed", do("cc", t))
	f.exit = 0
	f.existing = nil
	t.ImagePullPolicy = ""
	t.WorkingDir = "/w"
	o("docker pull", do("dd", t))
	o("docker workdir", js(f.created["WorkingDir"]))
	f.existing = nil
	write("img/Dockerfile", "FROM scratch\n")
	t.Image = "img"
	o("docker build", do("ee", t))
	o("docker build image", js(f.created["Image"]))

	// cancel a container that runs
	f.block, f.exit, f.stopped, f.once = true, 137, make(chan struct{}), sync.Once{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- proc.New("ee", t, log.New(io.Discard, "", 0), spec).Run(ctx, io.Discard, io.Discard)
	}()
	time.Sleep(500 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		o("docker cancel", ok(err))
	case <-time.After(15 * time.Second):
		o("docker cancel", "hang")
	}
}

// ---- a Kubernetes API server that only stores and records

type fakeKube struct {
	mu    sync.Mutex
	store map[string]map[string]any
	calls []string
}

func (f *fakeKube) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	p := r.URL.Path
	switch {
	case p == "/api/v1" && r.Method == "GET":
		fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"v1","resources":[{"name":"namespaces","kind":"Namespace","namespaced":false},{"name":"configmaps","kind":"ConfigMap","namespaced":true},{"name":"services","kind":"Service","namespaced":true}]}`)
	case p == "/apis/apps/v1":
		fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"apps/v1","resources":[{"name":"deployments","kind":"Deployment","namespaced":true}]}`)
	case strings.HasSuffix(p, "/pods"):
		if r.URL.Query().Get("watch") != "" {
			w.(http.Flusher).Flush()
			f.mu.Unlock()
			<-r.Context().Done()
			f.mu.Lock()
			return
		}
		f.calls = append(f.calls, "pods "+r.URL.Query().Get("labelSelector"))
		fmt.Fprint(w, `{"kind":"PodList","apiVersion":"v1","metadata":{"resourceVersion":"1"},"items":[]}`)
	case r.Method == "POST":
		x := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&x)
		m, _ := x["metadata"].(map[string]any)
		key := p + "/" + fmt.Sprint(m["name"])
		f.store[key] = x
		f.calls = append(f.calls, "POST "+key)
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(x)
	case r.Method == "DELETE":
		delete(f.store, p)
		f.calls = append(f.calls, "DELETE "+p)
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
	case r.Method == "GET":
		if x, ok := f.store[p]; ok {
			_ = json.NewEncoder(w).Encode(x)
			return
		}
		w.WriteHeader(404)
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
	}
}

func (f *fakeKube) take() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := strings.Join(f.calls, ", ")
	f.calls = nil
	return s
}

func kube() {
	f := &fakeKube{store: map[string]map[string]any{}}
	srv := httptest.NewServer(f)
	write("kubeconfig", fmt.Sprintf(`{apiVersion: v1, kind: Config, current-context: c, contexts: [{name: c, context: {cluster: c, user: u, namespace: ctxns}}], clusters: [{name: c, cluster: {server: "%s"}}], users: [{name: u, user: {}}]}`, srv.URL))
	os.Setenv("KUBECONFIG", "kubeconfig")
	const dep = "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d}\nspec: {selector: {matchLabels: {app: d}}, template: {metadata: {labels: {app: d}}}}"
	const svc = "apiVersion: v1\nkind: Service\nmetadata: {name: s, namespace: own}"
	const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: m, labels: {l: v}}\ndata: {k: %s}"
	const ns = "apiVersion: v1\nkind: Namespace\nmetadata: {name: nn}"
	write("k/man/all.yaml", strings.Join([]string{svc, dep, fmt.Sprintf(cm, "v1"), ns}, "\n---\n"))
	write("k/man/sub/more.yml", strings.ReplaceAll(fmt.Sprintf(cm, "z"), "name: m", "name: m2"))
	write("k/man/README.txt", "not: [yaml")
	t := types.Task{Manifests: types.Strings{"man"}, WorkingDir: "k"}
	r, _, _ := runProc("kk", t, types.Spec{})
	o("kube create", r, f.take())
	d := f.store["/apis/apps/v1/namespaces/ctxns/deployments/d"]
	m, _ := d["metadata"].(map[string]any)
	o("kube labels", js(m["labels"]), js(d["spec"]))
	c := f.store["/api/v1/namespaces/ctxns/configmaps/m"]
	m, _ = c["metadata"].(map[string]any)
	o("kube configmap", js(m["labels"]), js(c["data"]))
	r, _, _ = runProc("kk", t, types.Spec{})
	o("kube again", r, f.take())
	write("k/man/all.yaml", strings.Join([]string{svc, dep, fmt.Sprintf(cm, "v2"), ns}, "\n---\n"))
	r, _, _ = runProc("kk", t, types.Spec{})
	o("kube changed", r, f.take())
	t.Namespace = "taskns"
	t.Manifests = types.Strings{"man/sub"}
	r, _, _ = runProc("kk", t, types.Spec{})
	o("kube namespace", r, f.take())
	t.Manifests = types.Strings{"nosuch"}
	r, _, _ = runProc("kk", t, types.Spec{})
	o("kube missing", r)

	// with ports the task watches its pods until it is cancelled
	t.Manifests = types.Strings{"man/sub"}
	t.Ports = types.Ports{{ContainerPort: 80, HostPort: 8080}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- proc.New("kk", t, log.New(io.Discard, "", 0), types.Spec{}).Run(ctx, io.Discard, io.Discard)
	}()
	calls := ""
	for i := 0; i < 1000 && calls == ""; i++ {
		time.Sleep(20 * time.Millisecond)
		calls = f.take()
	}
	early := false
	select {
	case <-done:
		early = true
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	res := "early"
	if !early {
		select {
		case err := <-done:
			res = ok(err)
		case <-time.After(15 * time.Second):
			res = "hang"
		}
	}
	o("kube ports", calls, res)
}
