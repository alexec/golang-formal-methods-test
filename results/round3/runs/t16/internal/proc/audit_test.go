package proc

import (
	"bytes"
	"context"
	"encoding/json"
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

	"github.com/kitproj/kit/internal/types"
)

type sbuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *sbuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *sbuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestA_HostGrace(t *testing.T) {
	d := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	out := &sbuf{}
	p := New("s", types.Task{WorkingDir: d, Sh: "trap 'sleep 0.3; echo cleaned; exit 0' TERM; echo up; while :; do sleep 0.05; done"}, log.New(out, "", 0), types.Spec{})
	done := make(chan error)
	go func() { done <- p.Run(ctx, out, out) }()
	for !strings.Contains(out.String(), "up") {
		time.Sleep(10 * time.Millisecond)
	}
	s := time.Now()
	cancel()
	err := <-done
	t.Logf("Run returned %v after %v", err, time.Since(s))
	if !strings.Contains(out.String(), "cleaned") {
		t.Errorf("no cleanup inside grace period of 3s; err=%v", err)
	}
}

func TestA_HostBackgroundChild(t *testing.T) {
	g := int32(1)
	out := &sbuf{}
	s := time.Now()
	err := New("s", types.Task{Sh: "sleep 4 & exit 0"}, log.New(out, "", 0), types.Spec{TerminationGracePeriodSeconds: &g}).Run(context.Background(), out, out)
	t.Logf("after %v", time.Since(s))
	if err != nil {
		t.Errorf("command exited 0 but Run returned %v", err)
	}
}

func TestA_HostSurvivor(t *testing.T) {
	// a group member that ignores SIGTERM: is it dead when Run has returned?
	d := t.TempDir()
	g := int32(1)
	ctx, cancel := context.WithCancel(context.Background())
	out := &sbuf{}
	done := make(chan error)
	go func() {
		done <- New("s", types.Task{WorkingDir: d, Sh: `sh -c 'trap "" TERM; echo up; while :; do echo t >> tick; sleep 0.05; done' > up.txt 2>&1 & sleep 100`}, log.New(out, "", 0), types.Spec{TerminationGracePeriodSeconds: &g}).Run(ctx, out, out)
	}()
	for {
		if b, _ := os.ReadFile(filepath.Join(d, "up.txt")); len(b) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	sz := func() int { b, _ := os.ReadFile(filepath.Join(d, "tick")); return len(b) }
	a := sz()
	time.Sleep(300 * time.Millisecond)
	b := sz()
	time.Sleep(1500 * time.Millisecond)
	c := sz()
	time.Sleep(300 * time.Millisecond)
	if b > a {
		t.Errorf("child still writing after Run returned (%d -> %d); killed later by goroutine=%v", a, b, sz() == c)
	}
}

// --- fake docker

type fakeDocker struct {
	mu                    sync.Mutex
	created               bool
	labels                map[string]string
	image                 string
	creates, starts, pull int
	logs                  []byte
	pullFail              bool
	build                 string
	running               chan struct{}
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if i := strings.Index(p, "/v1."); i == 0 {
		p = p[strings.Index(p[1:], "/")+1:]
	}
	w.Header().Set("Api-Version", "1.47")
	w.Header().Set("Content-Type", "application/json")
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasSuffix(p, "/_ping"):
		w.Write([]byte("OK"))
	case p == "/info":
		w.Write([]byte("{}"))
	case p == "/containers/json":
		if f.created {
			json.NewEncoder(w).Encode([]any{map[string]any{"Id": "id1", "Names": []string{"/c"}, "Labels": f.labels}})
		} else {
			w.Write([]byte("[]"))
		}
	case p == "/images/create":
		f.pull++
		if f.pullFail {
			w.WriteHeader(500)
			w.Write([]byte(`{"message":"offline"}`))
		}
	case p == "/build":
		io.Copy(io.Discard, r.Body)
		w.Write([]byte(f.build))
	case p == "/containers/create":
		var c struct {
			Labels map[string]string
			Image  string
		}
		json.NewDecoder(r.Body).Decode(&c)
		if f.created {
			w.WriteHeader(409)
			w.Write([]byte(`{"message":"conflict"}`))
			return
		}
		f.creates++
		f.created, f.labels, f.image = true, c.Labels, c.Image
		w.WriteHeader(201)
		w.Write([]byte(`{"Id":"id1"}`))
	case strings.HasSuffix(p, "/start"):
		f.starts++
		w.WriteHeader(204)
	case strings.HasSuffix(p, "/logs"):
		w.Write(f.logs)
	case strings.HasSuffix(p, "/wait"):
		w.Write([]byte(`{"StatusCode":0}`))
	case strings.HasSuffix(p, "/stop"):
		w.WriteHeader(204)
	case r.Method == "DELETE":
		f.created = false
		w.WriteHeader(204)
	default:
		w.WriteHeader(404)
		w.Write([]byte(`{"message":"` + p + `"}`))
	}
}

func docker(t *testing.T, f *fakeDocker, task types.Task, spec types.Spec) (string, error) {
	srv := httptest.NewServer(f)
	defer srv.Close()
	t.Setenv("DOCKER_HOST", "tcp://"+srv.Listener.Addr().String())
	out := &sbuf{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err := New("c", task, log.New(out, "", 0), spec).Run(ctx, out, out)
	cancel()
	time.Sleep(200 * time.Millisecond)
	return out.String(), err
}

func TestA_DockerTTY(t *testing.T) {
	out, err := docker(t, &fakeDocker{logs: []byte("hello from a tty container\r\n")}, types.Task{Image: "x", TTY: true}, types.Spec{})
	if !strings.Contains(out, "hello from a tty container") {
		t.Errorf("tty output lost: err=%v out=%s", err, out)
	}
}
func TestA_DockerIfNotPresent(t *testing.T) {
	f := &fakeDocker{pullFail: true}
	_, err := docker(t, f, types.Task{Image: "x", ImagePullPolicy: "IfNotPresent"}, types.Spec{})
	if f.pull != 0 || err != nil {
		t.Errorf("pulls=%d err=%v (the image was never looked up locally)", f.pull, err)
	}
}
func TestA_DockerSpecEnvChange(t *testing.T) {
	f := &fakeDocker{}
	_, err := docker(t, f, types.Task{Image: "x"}, types.Spec{Env: types.EnvVars{"A": "1"}})
	_, err2 := docker(t, f, types.Task{Image: "x"}, types.Spec{Env: types.EnvVars{"A": "2"}})
	if f.creates != 2 {
		t.Errorf("creates=%d, want re-create when the workflow env changes (%v %v)", f.creates, err, err2)
	}
}
func TestA_DockerBuildError(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "Dockerfile"), []byte("FROM scratch\nRUN false\n"), 0644)
	f := &fakeDocker{build: `{"errorDetail":{"message":"RUN false: exit 1"},"error":"RUN false: exit 1"}` + "\n"}
	out, err := docker(t, f, types.Task{Image: d}, types.Spec{})
	if err == nil {
		t.Errorf("failed build ignored; container starts=%d image=%s\n%s", f.starts, f.image, out)
	}
}

// --- fake kubernetes

func kube(t *testing.T, manifests map[string]string, h http.HandlerFunc) *k8s {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	d := t.TempDir()
	kc := filepath.Join(d, "kubeconfig")
	os.WriteFile(kc, []byte(`{apiVersion: v1, kind: Config, clusters: [{name: c, cluster: {server: "`+srv.URL+`"}}], contexts: [{name: c, context: {cluster: c, user: u}}], users: [{name: u, user: {}}], current-context: c}`), 0600)
	t.Setenv("KUBECONFIG", kc)
	os.Mkdir(filepath.Join(d, "m"), 0755)
	for n, m := range manifests {
		os.WriteFile(filepath.Join(d, "m", n), []byte(m), 0644)
	}
	return New("k", types.Task{WorkingDir: d, Manifests: types.Strings{"m"}}, log.New(io.Discard, "", 0), types.Spec{}).(*k8s)
}

const resV1 = `{"kind":"APIResourceList","groupVersion":"v1","resources":[{"name":"configmaps","kind":"ConfigMap","namespaced":true},{"name":"namespaces","kind":"Namespace","namespaced":false}]}`
const resApps = `{"kind":"APIResourceList","groupVersion":"apps/v1","resources":[{"name":"deployments","kind":"Deployment","namespaced":true}]}`
const nf = `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`
const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a, namespace: ns1}\n"

type posts struct {
	mu sync.Mutex
	l  []string
}

func createServer(ps *posts) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1":
			io.WriteString(w, resV1)
		case r.URL.Path == "/apis/apps/v1":
			io.WriteString(w, resApps)
		case r.Method == "POST":
			ps.mu.Lock()
			ps.l = append(ps.l, r.URL.Path)
			ps.mu.Unlock()
			w.WriteHeader(201)
			io.Copy(w, r.Body)
		default:
			w.WriteHeader(404)
			io.WriteString(w, nf)
		}
	}
}

func TestA_K8sEmptyDocument(t *testing.T) {
	ps := &posts{}
	if err := kube(t, map[string]string{"a.yaml": cm}, createServer(ps)).Run(context.Background(), io.Discard, io.Discard); err != nil {
		t.Fatalf("control: %v", err)
	}
	for _, y := range []string{"# licence\n---\n" + cm, cm + "\n---\n"} {
		if err := kube(t, map[string]string{"a.yaml": y}, createServer(ps)).Run(context.Background(), io.Discard, io.Discard); err != nil {
			t.Errorf("%q: %v", y, err)
		}
	}
}

func TestA_K8sOrderAcrossFiles(t *testing.T) {
	ps := &posts{}
	err := kube(t, map[string]string{"a.yaml": cm, "z.yaml": "apiVersion: v1\nkind: Namespace\nmetadata: {name: ns1}\n"}, createServer(ps)).Run(context.Background(), io.Discard, io.Discard)
	if err != nil || len(ps.l) != 2 || ps.l[0] != "/api/v1/namespaces" {
		t.Errorf("err=%v creation order %v, want the namespace first", err, ps.l)
	}
}

func TestA_K8sMissingLabelsPanics(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()
	kube(t, map[string]string{"a.yaml": "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d, namespace: ns1}\nspec: {template: {spec: {containers: []}}}\n"}, createServer(&posts{})).Run(context.Background(), io.Discard, io.Discard)
}

func TestA_K8sDeleteWaitIgnoresCancel(t *testing.T) {
	deleted := make(chan struct{}, 1)
	k := kube(t, map[string]string{"a.yaml": cm}, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1":
			io.WriteString(w, resV1)
		case r.Method == "DELETE":
			deleted <- struct{}{}
			io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
		default: // e.g. held by a finalizer
			io.WriteString(w, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"a","namespace":"n"}}`)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- k.Run(ctx, io.Discard, io.Discard) }()
	<-deleted
	time.Sleep(500 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("Run still looping 5s after cancel")
	}
}

func TestA_HostArgsAppendRace(t *testing.T) {
	var c types.Strings
	json.Unmarshal([]byte(`["sh","-c","true"]`), &c) // append growth leaves cap 4
	tk := types.Task{Command: c, Args: types.Strings{"z"}}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		wg.Go(func() {
			<-start
			New("h", tk, log.New(io.Discard, "", 0), types.Spec{}).Run(context.Background(), io.Discard, io.Discard)
		})
	}
	close(start)
	wg.Wait()
}
