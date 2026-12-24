package checks

import (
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
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/proc"
	"github.com/kitproj/kit/internal/types"
)

func quiet() *log.Logger { return log.New(io.Discard, "", 0) }

func finish(t *testing.T, c <-chan error) error {
	t.Helper()
	select {
	case err := <-c:
		return err
	case <-time.After(patience):
		t.Fatal("Run did not return")
		return nil
	}
}

func TestHostProc(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	run := func(x types.Task) (string, string, error) {
		var out, errOut syncBuf
		c := make(chan error, 1)
		go func() {
			c <- proc.New("x", x, quiet(), types.Spec{TerminationGracePeriodSeconds: one()}).Run(context.Background(), &out, &errOut)
		}()
		err := finish(t, c)
		return out.String(), errOut.String(), err
	}
	out, errOut, err := run(types.Task{WorkingDir: dir, Command: types.Strings{"sh", "-c", `echo "$0|$1"; pwd; echo bad >&2`}, Args: types.Strings{"a b", "c"}})
	if err != nil || errOut != "bad\n" {
		t.Errorf("stderr %q, error %v", errOut, err)
	}
	if !strings.HasPrefix(out, "a b|c\n") || !strings.HasSuffix(strings.TrimSpace(out), filepath.Base(dir)) {
		t.Errorf("stdout %q", out)
	}
	if _, _, err := run(types.Task{Sh: "exit 7"}); err == nil || !strings.Contains(err.Error(), "7") {
		t.Errorf("want the exit code in the error, got %v", err)
	}
	if out, _, err := run(types.Task{}); err != nil || out != "" {
		t.Errorf("a no-op task: %q, %v", out, err)
	}
	// what a process leaves behind is stopped when the process exits
	if _, _, err := run(types.Task{WorkingDir: dir, Sh: "sleep 300 >/dev/null 2>&1 & echo $! > left"}); err != nil {
		t.Error(err)
	}
	e := &env{t: t, dir: dir}
	pid := e.pid("left")
	e.until("the left-over process stops", func() bool { return !alive(pid) })
}

// fakeDocker answers the part of the Docker API that the engine uses.
type fakeDocker struct {
	mu       sync.Mutex
	calls    []string
	exists   bool
	hash     string
	config   map[string]any
	exitCode int
	stopped  chan struct{}
	block    bool
	stopT    string
}

func (f *fakeDocker) saw(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		path = path[1+strings.Index(path[1:], "/"):]
	}
	w.Header().Set("Api-Version", "1.47")
	w.Header().Set("Content-Type", "application/json")
	if path == "/_ping" {
		return
	}
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+path)
	defer f.mu.Unlock()
	switch {
	case path == "/containers/json":
		l := []map[string]any{{"Id": "other", "Names": []string{"/web2"}, "Labels": map[string]string{}}}
		if f.exists {
			l = append(l, map[string]any{"Id": "cid", "Names": []string{"/web"}, "Labels": map[string]string{"kit.hash": f.hash}})
		}
		_ = json.NewEncoder(w).Encode(l)
	case path == "/info":
		fmt.Fprint(w, `{}`)
	case path == "/images/create":
		fmt.Fprint(w, `{"status":"pulled"}`)
	case path == "/containers/create":
		if f.exists {
			w.WriteHeader(409)
			fmt.Fprint(w, `{"message":"conflict"}`)
			return
		}
		f.config = map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&f.config)
		f.config["name"] = r.URL.Query().Get("name")
		f.exists = true
		if l, ok := f.config["Labels"].(map[string]any); ok {
			f.hash, _ = l["kit.hash"].(string)
		}
		w.WriteHeader(201)
		fmt.Fprint(w, `{"Id":"cid"}`)
	case r.Method == "DELETE":
		f.exists = false
		w.WriteHeader(204)
	case strings.HasSuffix(path, "/start"):
		w.WriteHeader(204)
	case strings.HasSuffix(path, "/stop"):
		f.stopT = r.URL.Query().Get("t")
		select {
		case <-f.stopped:
		default:
			close(f.stopped)
		}
		w.WriteHeader(204)
	case strings.HasSuffix(path, "/logs"):
		w.Header().Set("Content-Type", "application/octet-stream")
		for i, s := range []string{"to-stdout\n", "to-stderr\n"} {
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
			case <-r.Context().Done():
			}
			f.mu.Lock()
		}
	case strings.HasSuffix(path, "/wait"):
		fmt.Fprintf(w, `{"StatusCode":%d}`, f.exitCode)
	default:
		w.WriteHeader(404)
		fmt.Fprint(w, `{"message":"not found"}`)
	}
}

func get(m any, path ...string) any {
	for _, p := range path {
		x, ok := m.(map[string]any)
		if !ok {
			return nil
		}
		m = x[p]
	}
	return m
}

// This check sets DOCKER_HOST and KUBECONFIG, so it and TestKubernetes are not
// parallel.
func TestDocker(t *testing.T) {
	f := &fakeDocker{stopped: make(chan struct{})}
	srv := httptest.NewServer(f)
	defer srv.Close()
	t.Setenv("DOCKER_HOST", "tcp://"+srv.Listener.Addr().String())
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("DOCKER_CERT_PATH", "")
	task := types.Task{
		Image: "registry.local/web:1", Command: types.Strings{"serve"}, Args: types.Strings{"-v", "x y"}, User: "u", WorkingDir: "/w", TTY: false,
		Env: types.EnvVars{"A": "1"}, Ports: types.Ports{{ContainerPort: 80, HostPort: 8080}, {ContainerPort: 443}},
		VolumeMounts: []types.VolumeMount{{Name: "data", MountPath: "/data"}},
	}
	grace := int32(9)
	spec := types.Spec{Env: types.EnvVars{"B": "2"}, TerminationGracePeriodSeconds: &grace,
		Volumes: []types.Volume{{Name: "other", HostPath: types.HostPath{Path: "/o"}}, {Name: "data", HostPath: types.HostPath{Path: "d"}}}}
	var out, errOut syncBuf
	run := func(ctx context.Context, x types.Task) <-chan error {
		c := make(chan error, 1)
		go func() { c <- proc.New("web", x, quiet(), spec).Run(ctx, &out, &errOut) }()
		return c
	}
	if err := finish(t, run(context.Background(), task)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "to-stdout") || strings.Contains(out.String(), "to-stderr") || !strings.Contains(errOut.String(), "to-stderr") {
		t.Errorf("stdout %q, stderr %q", out.String(), errOut.String())
	}
	if f.saw("POST /images/create") != 1 || f.saw("POST /containers/cid/start") != 1 || f.saw("DELETE") != 0 {
		t.Errorf("calls: %v", f.calls)
	}
	wd, _ := os.Getwd()
	for _, c := range []struct {
		want any
		path []string
	}{
		{"web", []string{"name"}}, {"registry.local/web:1", []string{"Image"}}, {"u", []string{"User"}}, {"/w", []string{"WorkingDir"}},
		{[]any{"serve"}, []string{"Entrypoint"}}, {[]any{"-v", "x y"}, []string{"Cmd"}}, {[]any{"B=2", "A=1"}, []string{"Env"}},
		{map[string]any{"80/tcp": map[string]any{}, "443/tcp": map[string]any{}}, []string{"ExposedPorts"}},
		{[]any{wd + "/d:/data"}, []string{"HostConfig", "Binds"}},
	} {
		if got := get(f.config, c.path...); !reflect.DeepEqual(got, c.want) {
			t.Errorf("container %v is %v, want %v", c.path, got, c.want)
		}
	}
	for cp, hp := range map[string]string{"80/tcp": "8080", "443/tcp": "443"} {
		b, _ := get(f.config, "HostConfig", "PortBindings", cp).([]any)
		if len(b) != 1 || get(b[0], "HostPort") != hp {
			t.Errorf("port %s is bound to %v, want %s", cp, b, hp)
		}
	}

	// the same task again: reuse the container; a failure is reported
	f.exitCode = 5
	if err := finish(t, run(context.Background(), task)); err == nil || !strings.Contains(err.Error(), "5") {
		t.Errorf("want exit code 5, got %v", err)
	}
	if f.saw("DELETE") != 0 || f.saw("POST /images/create") != 1 || f.saw("POST /containers/cid/start") != 2 {
		t.Errorf("an unchanged container was not reused: %v", f.calls)
	}

	// a changed task: replace the container; cancel stops it
	f.exitCode, f.block = 0, true
	task.Args = types.Strings{"changed"}
	task.ImagePullPolicy = "Never"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := run(ctx, task)
	e := &env{t: t}
	e.until("third start", func() bool { return f.saw("POST /containers/cid/start") == 3 })
	if f.saw("DELETE /containers/cid") != 1 || f.saw("POST /images/create") != 1 {
		t.Errorf("a changed container was not replaced: %v", f.calls)
	}
	if f.saw("POST /containers/cid/stop") != 0 {
		t.Error("container stopped before cancel")
	}
	cancel()
	_ = finish(t, c)
	e.until("the container is stopped", func() bool { return f.saw("POST /containers/cid/stop") > 0 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopT != "9" {
		t.Errorf("grace period is %q, want 9", f.stopT)
	}
}

type fakeKube struct {
	mu      sync.Mutex
	objects map[string]map[string]any
	created []string
	deleted []string
}

func (f *fakeKube) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	missing := func() {
		w.WriteHeader(404)
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
	}
	switch path := r.URL.Path; {
	case path == "/api/v1":
		fmt.Fprint(w, `{"kind":"APIResourceList","groupVersion":"v1","resources":[
		 {"name":"namespaces","namespaced":false,"kind":"Namespace"},{"name":"configmaps","namespaced":true,"kind":"ConfigMap"},{"name":"services","namespaced":true,"kind":"Service"}]}`)
	case path == "/apis/apps/v1":
		fmt.Fprint(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"apps/v1","resources":[{"name":"deployments","namespaced":true,"kind":"Deployment"}]}`)
	case r.Method == "POST":
		o := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&o)
		key := path + "/" + fmt.Sprint(get(o, "metadata", "name"))
		f.objects[key] = o
		f.created = append(f.created, key)
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(o)
	case r.Method == "GET":
		if o, ok := f.objects[path]; ok {
			_ = json.NewEncoder(w).Encode(o)
			return
		}
		missing()
	case r.Method == "DELETE":
		delete(f.objects, path)
		f.deleted = append(f.deleted, path)
		fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
	default:
		missing()
	}
}

const manifest = `apiVersion: v1
kind: Service
metadata: {name: svc}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: dep, namespace: own}
spec:
  selector: {matchLabels: {app: x}}
  template: {metadata: {labels: {app: x}}}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: cm}
data: {k: VALUE}
---
apiVersion: v1
kind: Namespace
metadata: {name: ns}
`

func TestKubernetes(t *testing.T) {
	f := &fakeKube{objects: map[string]map[string]any{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	dir := t.TempDir()
	e := &env{t: t, dir: dir}
	e.write("kubeconfig", fmt.Sprintf(`{"apiVersion":"v1","kind":"Config","current-context":"c","contexts":[{"name":"c","context":{"cluster":"k","user":"u","namespace":"ctx"}}],
	 "clusters":[{"name":"k","cluster":{"server":%q}}],"users":[{"name":"u","user":{}}]}`, srv.URL))
	t.Setenv("KUBECONFIG", e.path("kubeconfig"))
	e.write("m/all.yaml", manifest)
	e.write("m/notes.txt", "not: [yaml")
	task := types.Task{WorkingDir: dir, Manifests: types.Strings{"m"}}
	run := func() {
		t.Helper()
		c := make(chan error, 1)
		go func() {
			c <- proc.New("app", task, quiet(), types.Spec{}).Run(context.Background(), io.Discard, io.Discard)
		}()
		if err := finish(t, c); err != nil {
			t.Fatal(err)
		}
	}
	run()
	ns, cm, dep, svc := "/api/v1/namespaces/ns", "/api/v1/namespaces/ctx/configmaps/cm", "/apis/apps/v1/namespaces/own/deployments/dep", "/api/v1/namespaces/ctx/services/svc"
	if want := []string{ns, cm, dep, svc}; !reflect.DeepEqual(f.created, want) {
		t.Errorf("created %v, want %v", f.created, want)
	}
	const label = "kit.kitproj.github.com/name"
	for k, o := range f.objects {
		if get(o, "metadata", "labels", label) != "app" {
			t.Errorf("%s has no name label", k)
		}
	}
	d := f.objects[dep]
	for _, l := range []any{get(d, "spec", "selector", "matchLabels"), get(d, "spec", "template", "metadata", "labels")} {
		if get(l, label) != "app" || get(l, "app") != "x" {
			t.Errorf("deployment labels are %v", l)
		}
	}
	run()
	if len(f.created) != 4 || len(f.deleted) != 0 {
		t.Errorf("unchanged manifests were applied again: created %v, deleted %v", f.created, f.deleted)
	}
	e.write("m/all.yaml", strings.Replace(manifest, "VALUE", "CHANGED", 1))
	run()
	if !reflect.DeepEqual(f.deleted, []string{cm}) || len(f.created) != 5 || get(f.objects[cm], "data", "k") != "CHANGED" {
		t.Errorf("changed manifest was not replaced: created %v, deleted %v", f.created, f.deleted)
	}
	task.Namespace = "picked"
	run()
	if f.objects["/api/v1/namespaces/picked/configmaps/cm"] == nil {
		t.Errorf("namespace of the task is not used: %v", f.created)
	}
	// errors must not be ignored
	c := make(chan error, 1)
	go func() {
		c <- proc.New("app", types.Task{WorkingDir: dir, Manifests: types.Strings{"none"}}, quiet(), types.Spec{}).Run(context.Background(), io.Discard, io.Discard)
	}()
	if err := finish(t, c); err == nil {
		t.Error("a missing manifest must be an error")
	}
}
