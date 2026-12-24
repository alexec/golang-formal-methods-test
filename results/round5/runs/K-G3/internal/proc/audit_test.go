package proc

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
	"strings"
	"sync"
	"testing"
	"time"

	"bytes"

	"github.com/kitproj/kit/internal/types"
)

// fakeDocker keeps one container and implements the calls container.Run makes.
type fakeDocker struct {
	mu     sync.Mutex
	labels map[string]string
	envs   []string
	raw    bool // TTY output is not multiplexed
	calls  []string
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	if i := strings.Index(p, "/containers"); i > 0 {
		p = p[i:]
	}
	f.calls = append(f.calls, r.Method+" "+p)
	w.Header().Set("Api-Version", "1.47")
	w.Header().Set("Content-Type", "application/json")
	switch {
	case p == "/containers/json":
		if f.labels == nil {
			io.WriteString(w, "[]")
			return
		}
		json.NewEncoder(w).Encode([]any{map[string]any{"Id": "c1", "Names": []string{"/t"}, "Labels": f.labels}})
	case p == "/containers/create":
		if f.labels != nil {
			w.WriteHeader(409)
			io.WriteString(w, `{"message":"conflict"}`)
			return
		}
		var b struct {
			Env    []string
			Labels map[string]string
		}
		json.NewDecoder(r.Body).Decode(&b)
		f.labels, f.envs = b.Labels, b.Env
		w.WriteHeader(201)
		io.WriteString(w, `{"Id":"c1"}`)
	case strings.HasSuffix(p, "/logs"):
		if f.raw {
			io.WriteString(w, "hello from tty\r\n")
			return
		}
		h := make([]byte, 8)
		h[0] = 1
		binary.BigEndian.PutUint32(h[4:], 6)
		w.Write(append(h, "hello\n"...))
	case strings.HasSuffix(p, "/wait"):
		io.WriteString(w, `{"StatusCode":0}`)
	case r.Method == "DELETE":
		f.labels = nil
		w.WriteHeader(204)
	default:
		w.WriteHeader(204)
	}
}

func runDocker(t *testing.T, f *fakeDocker, task types.Task, spec types.Spec) string {
	s := httptest.NewServer(f)
	defer s.Close()
	t.Setenv("DOCKER_HOST", "tcp://"+s.Listener.Addr().String())
	var out, lg bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	err := New("t", task, log.New(&lg, "", 0), spec).Run(ctx, &out, &out)
	cancel()
	time.Sleep(200 * time.Millisecond)
	t.Logf("err=%v out=%q log=%q", err, out.String(), lg.String())
	return out.String()
}

func TestAuditContainerTTY(t *testing.T) {
	task := types.Task{Image: "x", ImagePullPolicy: "Never"}
	if out := runDocker(t, &fakeDocker{}, task, types.Spec{}); !strings.Contains(out, "hello") {
		t.Fatalf("control (no tty) lost output: %q", out)
	}
	task.TTY = true
	if out := runDocker(t, &fakeDocker{raw: true}, task, types.Spec{}); !strings.Contains(out, "hello") {
		t.Errorf("tty: true: output lost: %q", out)
	}
}

func TestAuditContainerSpecEnvChange(t *testing.T) {
	f := &fakeDocker{}
	task := types.Task{Image: "x", ImagePullPolicy: "Never"}
	runDocker(t, f, task, types.Spec{Env: types.EnvVars{"A": "1"}})
	runDocker(t, f, task, types.Spec{Env: types.EnvVars{"A": "2"}})
	if fmt.Sprint(f.envs) != "[A=2]" {
		t.Errorf("workflow env changed A=1 -> A=2, container still has %v", f.envs)
	}
}

func kube(t *testing.T, h http.HandlerFunc) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/apps/v1":
			io.WriteString(w, `{"kind":"APIResourceList","groupVersion":"apps/v1","resources":[{"name":"deployments","kind":"Deployment","namespaced":true}]}`)
		case "/api/v1":
			io.WriteString(w, `{"kind":"APIResourceList","groupVersion":"v1","resources":[{"name":"configmaps","kind":"ConfigMap","namespaced":true}]}`)
		default:
			h(w, r)
		}
	}))
	t.Cleanup(s.Close)
	t.Chdir(t.TempDir())
	os.WriteFile("kc", []byte(fmt.Sprintf(`{apiVersion: v1, kind: Config, current-context: c, clusters: [{name: c, cluster: {server: "%s"}}], contexts: [{name: c, context: {cluster: c, user: u}}], users: [{name: u, user: {}}]}`, s.URL)), 0600)
	t.Setenv("KUBECONFIG", "kc")
}

func notFound(w http.ResponseWriter) {
	w.WriteHeader(404)
	io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
}

func apply(ctx context.Context, m string) error {
	os.WriteFile("m.yaml", []byte(m), 0600)
	return New("t", types.Task{Manifests: types.Strings{"m.yaml"}}, log.New(io.Discard, "", 0), types.Spec{}).Run(ctx, io.Discard, io.Discard)
}

func createOK(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		w.WriteHeader(201)
		io.Copy(w, r.Body)
		return
	}
	notFound(w)
}

const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: a\n"

func TestAuditK8sMatchExpressions(t *testing.T) {
	kube(t, createOK)
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic (kit has no recover here, so it crashes): %v", r)
		}
	}()
	if err := apply(context.Background(), `{apiVersion: apps/v1, kind: Deployment, metadata: {name: d}, spec: {selector: {matchExpressions: [{key: a, operator: Exists}]}, template: {metadata: {labels: {a: b}}}}}`); err != nil {
		t.Error(err)
	}
}

func TestAuditK8sTrailingSeparator(t *testing.T) {
	kube(t, createOK)
	if err := apply(context.Background(), cm); err != nil {
		t.Fatalf("control: %v", err)
	}
	if err := apply(context.Background(), cm+"\n---\n"); err != nil {
		t.Errorf("manifest that ends with a --- line: %v", err)
	}
}

func TestAuditK8sDeleteWaitIgnoresCancel(t *testing.T) {
	kube(t, func(w http.ResponseWriter, r *http.Request) { // object with a finalizer: never disappears
		io.WriteString(w, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"a","namespace":"default"}}`)
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- apply(ctx, cm) }()
	select {
	case err := <-done:
		t.Log(err)
	case <-time.After(6 * time.Second):
		t.Error("Run still blocked 5s after ctx was cancelled")
	}
}
