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
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/docker/docker/pkg/stdcopy"
	"github.com/kitproj/kit/internal/types"
)

// fakeDocker implements the few Docker API calls that container.Run uses.
type fakeDocker struct {
	mu        sync.Mutex
	calls     []string
	labels    map[string]string
	exists    bool
	tty       bool
	buildBody string
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	f.calls = append(f.calls, r.Method+" "+p)
	w.Header().Set("Api-Version", "1.43")
	w.Header().Set("Content-Type", "application/json")
	switch {
	case strings.HasSuffix(p, "/_ping"):
	case strings.HasSuffix(p, "/containers/json"):
		if !f.exists {
			io.WriteString(w, "[]")
			return
		}
		json.NewEncoder(w).Encode([]map[string]any{{"Id": "cid", "Names": []string{"/task"}, "Labels": f.labels}})
	case strings.HasSuffix(p, "/containers/create"):
		var b struct {
			Labels map[string]string
			Tty    bool
		}
		json.NewDecoder(r.Body).Decode(&b)
		if f.exists {
			w.WriteHeader(409)
			io.WriteString(w, `{"message":"conflict"}`)
			return
		}
		f.exists, f.labels, f.tty = true, b.Labels, b.Tty
		w.WriteHeader(201)
		io.WriteString(w, `{"Id":"cid"}`)
	case strings.HasSuffix(p, "/logs"):
		if f.tty {
			io.WriteString(w, "hello from container\r\n") // the API sends raw bytes for a TTY
		} else {
			stdcopy.NewStdWriter(w, stdcopy.Stdout).Write([]byte("hello from container\n"))
		}
	case strings.HasSuffix(p, "/wait"):
		io.WriteString(w, `{"StatusCode":0}`)
	case strings.HasSuffix(p, "/build"):
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, f.buildBody)
	case r.Method == "DELETE":
		f.exists = false
		w.WriteHeader(204)
	default:
		if strings.HasSuffix(p, "/start") || strings.HasSuffix(p, "/stop") {
			w.WriteHeader(204)
		} else {
			io.WriteString(w, "{}")
		}
	}
}
func (f *fakeDocker) saw(s string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Contains(strings.Join(f.calls, "\n"), s)
}

func dockerEnv(t *testing.T, f *fakeDocker) {
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(s.URL, "http://"))
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("DOCKER_CERT_PATH", "")
	t.Setenv("DOCKER_API_VERSION", "")
}
func run(t *testing.T, tk types.Task, sp types.Spec) (string, error) {
	var out, lg bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	err := New("task", tk, log.New(&lg, "", 0), sp).Run(ctx, &out, &out)
	t.Logf("err=%v log=%q", err, lg.String())
	s := out.String()
	cancel()
	time.Sleep(100 * time.Millisecond)
	return s, err
}

func TestAuditTTYLogs(t *testing.T) {
	for _, tty := range []bool{false, true} {
		t.Run(fmt.Sprint(tty), func(t *testing.T) {
			dockerEnv(t, &fakeDocker{})
			out, err := run(t, types.Task{Image: "localhost:5000/x", ImagePullPolicy: "Never", TTY: tty}, types.Spec{})
			if err != nil || !strings.Contains(out, "hello from container") {
				t.Fatalf("out=%q err=%v", out, err)
			}
		})
	}
}
func TestAuditSpecEnvChangeReusesContainer(t *testing.T) {
	f := &fakeDocker{}
	dockerEnv(t, f)
	tk := types.Task{Image: "localhost:5000/x", ImagePullPolicy: "Never"}
	run(t, tk, types.Spec{Env: types.EnvVars{"A": "1"}})
	run(t, tk, types.Spec{Env: types.EnvVars{"A": "2"}})
	if !f.saw("DELETE") {
		t.Fatal("workflow env changed A=1 -> A=2 but the old container was reused")
	}
}
func TestAuditDockerfileChangeNotRebuilt(t *testing.T) {
	f := &fakeDocker{buildBody: `{"stream":"ok"}`}
	dockerEnv(t, f)
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "Dockerfile"), []byte("FROM scratch\n"), 0600)
	tk := types.Task{Image: d}
	run(t, tk, types.Spec{})
	os.WriteFile(filepath.Join(d, "Dockerfile"), []byte("FROM scratch\nENV A=2\n"), 0600)
	run(t, tk, types.Spec{})
	n := 0
	for _, c := range f.calls {
		if strings.HasSuffix(c, "/build") {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("builds=%d, want 2", n)
	}
}
func TestAuditBuildErrorIgnored(t *testing.T) {
	f := &fakeDocker{buildBody: `{"errorDetail":{"message":"RUN false returned 1"},"error":"RUN false returned 1"}`}
	dockerEnv(t, f)
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "Dockerfile"), []byte("FROM scratch\nRUN false\n"), 0600)
	if _, err := run(t, types.Task{Image: d}, types.Spec{}); err == nil {
		t.Fatalf("build failed but Run returned nil; container started=%v", f.saw("/start"))
	}
}

// fakeKube serves discovery for core/v1 and apps/v1. conflict makes objects exist for ever.
type fakeKube struct {
	mu      sync.Mutex
	created []string
	exists  bool
}

func (f *fakeKube) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/api/v1":
		io.WriteString(w, `{"kind":"APIResourceList","groupVersion":"v1","resources":[{"name":"configmaps","kind":"ConfigMap","namespaced":true},{"name":"namespaces","kind":"Namespace"}]}`)
	case r.URL.Path == "/apis/apps/v1":
		io.WriteString(w, `{"kind":"APIResourceList","groupVersion":"apps/v1","resources":[{"name":"deployments","kind":"Deployment","namespaced":true}]}`)
	case r.Method == "POST":
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.created = append(f.created, r.URL.Path)
		f.mu.Unlock()
		w.WriteHeader(201)
		w.Write(b)
	case r.Method == "GET" && f.exists:
		io.WriteString(w, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"c","namespace":"default"}}`)
	case r.Method == "DELETE":
		io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
	default:
		w.WriteHeader(404)
		io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
	}
}
func kube(t *testing.T, f *fakeKube, files map[string]string) types.Task {
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	d := t.TempDir()
	kc := filepath.Join(d, "kubeconfig")
	os.WriteFile(kc, []byte(fmt.Sprintf(`{apiVersion: v1, kind: Config, current-context: c, clusters: [{name: c, cluster: {server: "%s"}}], users: [{name: u, user: {}}], contexts: [{name: c, context: {cluster: c, user: u}}]}`, s.URL)), 0600)
	t.Setenv("KUBECONFIG", kc)
	m := filepath.Join(d, "m")
	os.Mkdir(m, 0755)
	for n, b := range files {
		os.WriteFile(filepath.Join(m, n), []byte(b), 0600)
	}
	return types.Task{Manifests: types.Strings{m}}
}

const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n"

func TestAuditK8sControl(t *testing.T) {
	if _, err := run(t, kube(t, &fakeKube{}, map[string]string{"a.yaml": cm}), types.Spec{}); err != nil {
		t.Fatal(err)
	}
}
func TestAuditK8sEmptyDoc(t *testing.T) {
	if _, err := run(t, kube(t, &fakeKube{}, map[string]string{"a.yaml": "# licence\n---\n" + cm}), types.Spec{}); err != nil {
		t.Fatalf("comment-only document: %v", err)
	}
}
func TestAuditK8sNoMatchLabels(t *testing.T) {
	tk := kube(t, &fakeKube{}, map[string]string{"a.yaml": `
apiVersion: apps/v1
kind: Deployment
metadata: {name: d}
spec:
  selector: {matchExpressions: [{key: app, operator: In, values: [x]}]}
  template: {metadata: {labels: {app: x}}, spec: {containers: [{name: c, image: i}]}}
`})
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panic: %v", r)
		}
	}()
	run(t, tk, types.Spec{})
}
func TestAuditK8sNamespaceAcrossFiles(t *testing.T) {
	f := &fakeKube{}
	tk := kube(t, f, map[string]string{
		"a.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c, namespace: ns1}\n",
		"b.yaml": "apiVersion: v1\nkind: Namespace\nmetadata: {name: ns1}\n"})
	run(t, tk, types.Spec{})
	if len(f.created) != 2 || f.created[0] != "/api/v1/namespaces" {
		t.Fatalf("create order %v", f.created)
	}
}
func TestAuditK8sDeleteWaitIgnoresCancel(t *testing.T) {
	tk := kube(t, &fakeKube{exists: true}, map[string]string{"a.yaml": cm})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		New("task", tk, log.New(io.Discard, "", 0), types.Spec{}).Run(ctx, io.Discard, io.Discard)
		close(done)
	}()
	time.Sleep(1500 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return 5s after cancel")
	}
}

func TestAuditIfNotPresentPulls(t *testing.T) {
	f := &fakeDocker{}
	dockerEnv(t, f)
	run(t, types.Task{Image: "localhost:5000/x", ImagePullPolicy: "IfNotPresent"}, types.Spec{})
	if f.saw("/images/create") && !f.saw("GET /v1.43/images/") {
		t.Fatalf("pulled without a check for a local image: %q", f.calls)
	}
}
