package proc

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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

type buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *buf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *buf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func waitFile(t *testing.T, p string) string {
	for range 500 {
		if b, err := os.ReadFile(p); err == nil && strings.HasSuffix(string(b), "\n") {
			return strings.TrimSpace(string(b))
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no " + p)
	return ""
}

func TestAuditHostGrace(t *testing.T) {
	t.Chdir(t.TempDir())
	out := &buf{}
	task := types.Task{Sh: `trap 'sleep 0.5; echo x > cleaned; exit 0' TERM; echo r > ready; while :; do sleep 0.05; done`}
	p := New("a", task, log.New(out, "", 0), types.Spec{})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { waitFile(t, "ready"); cancel() }()
	err := p.Run(ctx, out, out)
	time.Sleep(time.Second)
	if _, e := os.Stat("cleaned"); e != nil {
		t.Errorf("TERM handler did not finish within the 3s grace period: Run err=%v, log=%s", err, out)
	}
}

func TestAuditHostRunReturnsBeforeGroupIsDead(t *testing.T) {
	t.Chdir(t.TempDir())
	out := &buf{}
	task := types.Task{Sh: `sh -c 'trap "" TERM; echo $$ > pid; while :; do sleep 0.1; done' >/dev/null 2>&1 & wait`}
	p := New("a", task, log.New(out, "", 0), types.Spec{})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { waitFile(t, "pid"); time.Sleep(100 * time.Millisecond); cancel() }()
	p.Run(ctx, out, out)
	pid, _ := strconv.Atoi(waitFile(t, "pid"))
	time.Sleep(200 * time.Millisecond)
	if syscall.Kill(pid, 0) == nil {
		t.Errorf("Run returned, group member is still alive; only a detached goroutine will kill it")
	}
	time.Sleep(3500 * time.Millisecond)
	st, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	t.Logf("after the grace period: kill(pid,0)=%v stat=%.60s", syscall.Kill(pid, 0), st)
}

type docker struct {
	mu      sync.Mutex
	calls   []string
	env     []string
	labels  map[string]string
	exists  bool
	tty     bool
	buildEr bool
}

func (d *docker) has(s string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, c := range d.calls {
		if strings.Contains(c, s) {
			n++
		}
	}
	return n
}

func (d *docker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, r.Method+" "+r.URL.Path)
	w.Header().Set("Api-Version", "1.47")
	w.Header().Set("Content-Type", "application/json")
	p := r.URL.Path
	switch {
	case strings.HasSuffix(p, "/_ping"):
	case strings.HasSuffix(p, "/containers/json"):
		if d.exists {
			json.NewEncoder(w).Encode([]any{map[string]any{"Id": "id1", "Names": []string{"/a"}, "Labels": d.labels}})
		} else {
			io.WriteString(w, "[]")
		}
	case strings.HasSuffix(p, "/containers/create"):
		if d.exists {
			w.WriteHeader(409)
			io.WriteString(w, `{"message":"conflict"}`)
			return
		}
		var c struct {
			Env    []string
			Labels map[string]string
		}
		json.NewDecoder(r.Body).Decode(&c)
		d.exists, d.env, d.labels = true, c.Env, c.Labels
		w.WriteHeader(201)
		io.WriteString(w, `{"Id":"id1"}`)
	case strings.HasSuffix(p, "/start"), strings.HasSuffix(p, "/stop"):
		w.WriteHeader(204)
	case strings.HasSuffix(p, "/logs"):
		if d.tty {
			io.WriteString(w, "hello from tty\r\n")
		} else {
			h := make([]byte, 8)
			h[0] = 1
			binary.BigEndian.PutUint32(h[4:], 6)
			w.Write(append(h, "hello\n"...))
		}
	case strings.HasSuffix(p, "/wait"):
		io.WriteString(w, `{"StatusCode":0}`)
	case strings.HasSuffix(p, "/build"):
		io.Copy(io.Discard, r.Body)
		if d.buildEr {
			io.WriteString(w, `{"errorDetail":{"message":"RUN failed"},"error":"RUN failed"}`+"\n")
		}
	case r.Method == "DELETE":
		d.exists = false
		w.WriteHeader(204)
	default:
		io.WriteString(w, "{}")
	}
}

func dockerRun(t *testing.T, d *docker, task types.Task, spec types.Spec) (string, error) {
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	s := httptest.NewServer(d)
	defer s.Close()
	t.Setenv("DOCKER_HOST", "tcp://"+s.Listener.Addr().String())
	out := &buf{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err := New("a", task, log.New(out, "", 0), spec).Run(ctx, out, out)
	cancel()
	time.Sleep(200 * time.Millisecond)
	return out.String(), err
}

func TestAuditDockerControl(t *testing.T) {
	d := &docker{}
	out, err := dockerRun(t, d, types.Task{Image: "busybox"}, types.Spec{})
	if err != nil || !strings.Contains(out, "hello") || d.has("/images/create") != 1 {
		t.Fatal(err, out, d.calls)
	}
}

func TestAuditDockerSpecEnvChange(t *testing.T) {
	d := &docker{}
	dockerRun(t, d, types.Task{Image: "busybox"}, types.Spec{Env: types.EnvVars{"A": "1"}})
	out, err := dockerRun(t, d, types.Task{Image: "busybox"}, types.Spec{Env: types.EnvVars{"A": "2"}})
	if fmt.Sprint(d.env) != "[A=2]" {
		t.Errorf("container env is %v, want [A=2]; err=%v out=%s", d.env, err, out)
	}
}

func TestAuditDockerRebuildOnSourceChange(t *testing.T) {
	t.Chdir(t.TempDir())
	os.Mkdir("img", 0755)
	os.WriteFile("img/Dockerfile", []byte("FROM a\n"), 0644)
	d := &docker{}
	dockerRun(t, d, types.Task{Image: "img"}, types.Spec{})
	os.WriteFile("img/Dockerfile", []byte("FROM b\n"), 0644)
	out, err := dockerRun(t, d, types.Task{Image: "img"}, types.Spec{})
	if n := d.has("/build"); n != 2 {
		t.Errorf("%d builds after the Dockerfile changed, want 2; err=%v out=%s", n, err, out)
	}
}

func TestAuditDockerBuildError(t *testing.T) {
	t.Chdir(t.TempDir())
	os.Mkdir("img", 0755)
	os.WriteFile("img/Dockerfile", []byte("FROM a\nRUN false\n"), 0644)
	d := &docker{buildEr: true}
	out, err := dockerRun(t, d, types.Task{Image: "img"}, types.Spec{})
	if err == nil {
		t.Errorf("Run succeeded after a failed build; container starts=%d out=%s", d.has("/start"), out)
	}
}

func TestAuditDockerTTY(t *testing.T) {
	out, err := dockerRun(t, &docker{tty: true}, types.Task{Image: "busybox", TTY: true}, types.Spec{})
	if !strings.Contains(out, "hello from tty") {
		t.Errorf("tty output lost: err=%v out=%s", err, out)
	}
}

func kube(t *testing.T, manifest string, h http.HandlerFunc) *k8s {
	t.Chdir(t.TempDir())
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1":
			io.WriteString(w, `{"kind":"APIResourceList","groupVersion":"v1","resources":[{"name":"configmaps","namespaced":true,"kind":"ConfigMap"}]}`)
		case "/apis/apps/v1":
			io.WriteString(w, `{"kind":"APIResourceList","groupVersion":"apps/v1","resources":[{"name":"deployments","namespaced":true,"kind":"Deployment"}]}`)
		default:
			h(w, r)
		}
	}))
	t.Cleanup(s.Close)
	os.WriteFile("kc", []byte(fmt.Sprintf(`{"apiVersion":"v1","kind":"Config","current-context":"c","contexts":[{"name":"c","context":{"cluster":"c","user":"u"}}],"clusters":[{"name":"c","cluster":{"server":%q}}],"users":[{"name":"u","user":{}}]}`, s.URL)), 0600)
	t.Setenv("KUBECONFIG", "kc")
	os.WriteFile("m.yaml", []byte(manifest), 0644)
	return New("a", types.Task{Manifests: types.Strings{"m.yaml"}}, log.New(io.Discard, "", 0), types.Spec{}).(*k8s)
}

func created(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		w.WriteHeader(404)
		io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		return
	}
	w.WriteHeader(201)
	io.Copy(w, r.Body)
}

const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: x}\n"

func TestAuditK8sControl(t *testing.T) {
	if err := kube(t, cm, created).Run(t.Context(), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestAuditK8sEmptyDocument(t *testing.T) {
	if err := kube(t, "# header\n---\n"+cm, created).Run(t.Context(), io.Discard, io.Discard); err != nil {
		t.Error(err)
	}
}

func TestAuditK8sNoMatchLabels(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()
	m := `apiVersion: apps/v1
kind: Deployment
metadata: {name: x}
spec:
  selector: {matchExpressions: [{key: app, operator: In, values: [x]}]}
  template: {metadata: {labels: {app: x}}, spec: {containers: []}}
`
	t.Log(kube(t, m, created).Run(t.Context(), io.Discard, io.Discard))
}

func TestAuditK8sDeleteWaitIgnoresCancel(t *testing.T) {
	deleted := make(chan struct{}, 1)
	k := kube(t, cm, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			deleted <- struct{}{}
			io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
			return
		}
		// still there: a finalizer holds it
		io.WriteString(w, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"x","namespace":"default","annotations":{}}}`)
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- k.Run(ctx, io.Discard, io.Discard) }()
	<-deleted
	time.Sleep(500 * time.Millisecond) // Run is now in the wait loop
	cancel()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Error("Run did not return 6s after cancel")
	}
}

func TestAuditDockerIfNotPresent(t *testing.T) {
	d := &docker{}
	_, err := dockerRun(t, d, types.Task{Image: "busybox", ImagePullPolicy: "IfNotPresent"}, types.Spec{})
	if n := d.has("/images/create"); n != 0 {
		t.Errorf("pulled %d time(s) without looking for a local image; err=%v calls=%v", n, err, d.calls)
	}
}
