package proc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// fakeDocker is a minimal Docker API. Tests assert the EXPECTED behaviour.
type fakeDocker struct {
	mu      sync.Mutex
	calls   []string
	labels  map[string]string
	env     []string
	exists  bool
	tty     bool
	buildLn string
}

func (d *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := r.URL.Path
	if i := strings.Index(p[1:], "/"); strings.HasPrefix(p, "/v1.") && i > 0 {
		p = p[i+1:]
	}
	d.calls = append(d.calls, r.Method+" "+p)
	w.Header().Set("Api-Version", "1.45")
	w.Header().Set("Content-Type", "application/json")
	switch {
	case p == "/containers/json":
		if !d.exists {
			fmt.Fprint(w, "[]")
			return
		}
		json.NewEncoder(w).Encode([]map[string]any{{"Id": "id1", "Names": []string{"/t"}, "Labels": d.labels}})
	case p == "/containers/create":
		if d.exists {
			w.WriteHeader(409)
			fmt.Fprint(w, `{"message":"conflict"}`)
			return
		}
		var b struct {
			Env    []string
			Labels map[string]string
		}
		json.NewDecoder(r.Body).Decode(&b)
		d.env, d.labels, d.exists = b.Env, b.Labels, true
		w.WriteHeader(201)
		fmt.Fprint(w, `{"Id":"id1"}`)
	case strings.HasSuffix(p, "/logs"):
		if d.tty {
			fmt.Fprint(w, "hello from a tty\n") // raw stream, as Docker sends for Tty:true
		} else {
			w.Write(append([]byte{1, 0, 0, 0, 0, 0, 0, 6}, "hello\n"...))
		}
	case strings.HasSuffix(p, "/wait"):
		fmt.Fprint(w, `{"StatusCode":0}`)
	case p == "/build":
		io.Copy(io.Discard, r.Body)
		fmt.Fprintln(w, d.buildLn)
	case r.Method == "DELETE":
		d.exists = false
		w.WriteHeader(204)
	default:
		if strings.HasSuffix(p, "/start") || strings.HasSuffix(p, "/stop") {
			w.WriteHeader(204)
			return
		}
		fmt.Fprint(w, "{}")
	}
}

func docker(t *testing.T, d *fakeDocker) func(types.Task, types.Spec) (string, error) {
	t.Chdir(t.TempDir())
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+srv.Listener.Addr().String())
	return func(task types.Task, spec types.Spec) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer func() { cancel(); time.Sleep(100 * time.Millisecond) }()
		var out, lg bytes.Buffer
		err := New("t", task, log.New(&lg, "", 0), spec).Run(ctx, &out, io.Discard)
		t.Logf("err=%v out=%q log=%q", err, out.String(), lg.String())
		return out.String(), err
	}
}

func TestContainerBaseline(t *testing.T) {
	d := &fakeDocker{}
	out, err := docker(t, d)(types.Task{Image: "x", ImagePullPolicy: "Never"}, types.Spec{})
	if err != nil || out != "hello\n" {
		t.Fatal(out, err)
	}
}

func TestContainerTTYOutput(t *testing.T) {
	out, _ := docker(t, &fakeDocker{tty: true})(types.Task{Image: "x", ImagePullPolicy: "Never", TTY: true}, types.Spec{})
	if !strings.Contains(out, "hello from a tty") {
		t.Errorf("output of a tty container is lost: %q", out)
	}
}

func TestContainerSpecEnvChange(t *testing.T) {
	d := &fakeDocker{}
	run := docker(t, d)
	task := types.Task{Image: "x", ImagePullPolicy: "Never"}
	run(task, types.Spec{Env: types.EnvVars{"A": "1"}})
	run(task, types.Spec{Env: types.EnvVars{"A": "2"}})
	d.mu.Lock()
	defer d.mu.Unlock()
	if fmt.Sprint(d.env) != "[A=2]" {
		t.Errorf("container still has env %v after the workflow env changed to A=2", d.env)
	}
}

func TestContainerBuildError(t *testing.T) {
	d := &fakeDocker{buildLn: `{"errorDetail":{"message":"RUN failed"},"error":"RUN failed"}`}
	run := docker(t, d)
	os.Mkdir("img", 0755)
	os.WriteFile("img/Dockerfile", []byte("FROM scratch\nRUN false\n"), 0644)
	if _, err := run(types.Task{Image: "img"}, types.Spec{}); err == nil {
		d.mu.Lock()
		defer d.mu.Unlock()
		t.Errorf("a failed image build is reported as success; calls: %v", d.calls)
	}
}

func TestHostBackgroundChild(t *testing.T) {
	start := time.Now()
	h := New("t", types.Task{Sh: "sleep 3 & exit 0"}, log.New(io.Discard, "", 0), types.Spec{})
	h.Run(context.Background(), &bytes.Buffer{}, &bytes.Buffer{})
	if d := time.Since(start); d > time.Second {
		t.Errorf("Run returned %v after a process that exited at once", d)
	}
}

func kube(t *testing.T, manifest string, h http.HandlerFunc) *k8s {
	t.Chdir(t.TempDir())
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	os.WriteFile("kc", []byte(`{apiVersion: v1, kind: Config, current-context: c, contexts: [{name: c, context: {cluster: c, user: u}}], users: [{name: u, user: {}}], clusters: [{name: c, cluster: {server: "`+srv.URL+`"}}]}`), 0600)
	t.Setenv("KUBECONFIG", "kc")
	os.WriteFile("m.yaml", []byte(manifest), 0644)
	return New("t", types.Task{Manifests: types.Strings{"m.yaml"}}, log.New(io.Discard, "", 0), types.Spec{}).(*k8s)
}

func api(created *[]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1":
			fmt.Fprint(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"v1","resources":[{"name":"configmaps","kind":"ConfigMap","namespaced":true}]}`)
		case r.URL.Path == "/apis/apps/v1":
			fmt.Fprint(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"apps/v1","resources":[{"name":"deployments","kind":"Deployment","namespaced":true}]}`)
		case r.Method == "POST":
			b, _ := io.ReadAll(r.Body)
			*created = append(*created, string(b))
			w.Write(b)
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		}
	}
}

const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: %s}\n"

func TestK8sBaseline(t *testing.T) {
	var c []string
	k := kube(t, fmt.Sprintf(cm, "a")+"---\n"+fmt.Sprintf(cm, "b"), api(&c))
	if err := k.Run(context.Background(), io.Discard, io.Discard); err != nil || len(c) != 2 {
		t.Fatal(err, c)
	}
}

func TestK8sEmptyDocument(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()
	var c []string
	k := kube(t, fmt.Sprintf(cm, "a")+"\n---\n# nothing\n", api(&c))
	if err := k.Run(context.Background(), io.Discard, io.Discard); err != nil || len(c) != 1 {
		t.Errorf("err=%v created=%d", err, len(c))
	}
}

func TestK8sSeparatorVariants(t *testing.T) {
	var c []string
	k := kube(t, fmt.Sprintf(cm, "a")+"--- # second\n"+fmt.Sprintf(cm, "b"), api(&c))
	if err := k.Run(context.Background(), io.Discard, io.Discard); err != nil || len(c) != 2 {
		t.Errorf("err=%v created %d of 2: %v", err, len(c), c)
	}
}

func TestK8sDeploymentMatchExpressions(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()
	var c []string
	k := kube(t, `{apiVersion: apps/v1, kind: Deployment, metadata: {name: d}, spec: {selector: {matchExpressions: [{key: app, operator: In, values: [x]}]}, template: {metadata: {labels: {app: x}}}}}`, api(&c))
	if err := k.Run(context.Background(), io.Discard, io.Discard); err != nil {
		t.Error(err)
	}
}

func TestK8sDeleteWaitIgnoresCancel(t *testing.T) {
	k := kube(t, fmt.Sprintf(cm, "a"), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1" {
			api(nil)(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json") // a finalizer keeps the object
		fmt.Fprint(w, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"a","namespace":"default"}}`)
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { k.Run(ctx, io.Discard, io.Discard); close(done) }()
	time.Sleep(1500 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Error("Run did not return 8s after cancel")
	}
}
