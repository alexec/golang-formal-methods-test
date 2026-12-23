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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func grace(n int32) types.Spec { return types.Spec{TerminationGracePeriodSeconds: &n} }

func TestAuditHostGrace(t *testing.T) {
	d := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	p := New("x", types.Task{Sh: `trap 'sleep 0.5; echo ok > clean; exit 0' TERM; echo up > up; while :; do sleep 0.1; done`, WorkingDir: d}, log.New(io.Discard, "", 0), grace(5))
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- p.Run(ctx, io.Discard, io.Discard) }()
	time.Sleep(500 * time.Millisecond)
	cancel()
	err := <-done
	time.Sleep(time.Second)
	if _, e := os.Stat(filepath.Join(d, "clean")); e != nil {
		t.Errorf("SIGTERM handler did not finish, grace 5s; Run returned %v after %v", err, time.Since(start)-1500*time.Millisecond)
	}
}

// Run returns while a TERM-ignoring child is alive; kit exits before the delayed SIGKILL.
func TestAuditHostRunReturnsBeforeGroupIsDead(t *testing.T) {
	d := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	p := New("x", types.Task{Sh: `sh -c 'trap "" TERM; echo $$ > pid; while :; do sleep 0.1; done' >/dev/null 2>&1 & wait`, WorkingDir: d}, log.New(io.Discard, "", 0), grace(2))
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx, io.Discard, io.Discard) }()
	time.Sleep(500 * time.Millisecond)
	cancel()
	<-done
	b, _ := os.ReadFile(filepath.Join(d, "pid"))
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	alive := pid > 0 && syscall.Kill(pid, 0) == nil
	time.Sleep(3 * time.Second)
	later := syscall.Kill(pid, 0) == nil
	if alive {
		t.Errorf("child %d alive when Run returned; alive 3s later (kit still running): %v\n%s", pid, later, state(pid))
	}
}

// a minimal Docker daemon
type fakeDocker struct {
	mu        sync.Mutex
	exists    bool
	running   bool
	hash      string
	calls     []string
	exit      int
	logs      []byte
	pullBody  string
	buildBody string
	dead      chan struct{}
	onList    func(n int)
	lists     int
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if i := strings.Index(path[1:], "/"); strings.HasPrefix(path, "/v1") {
		path = path[i+1:]
	}
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+path)
	f.mu.Unlock()
	w.Header().Set("Api-Version", "1.41")
	w.Header().Set("Content-Type", "application/json")
	switch {
	case path == "/_ping":
	case path == "/info":
		fmt.Fprint(w, `{}`)
	case path == "/containers/json":
		f.mu.Lock()
		f.lists++
		n, cb := f.lists, f.onList
		f.mu.Unlock()
		if cb != nil {
			cb(n)
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if !f.exists {
			fmt.Fprint(w, `[]`)
			return
		}
		_ = json.NewEncoder(w).Encode([]any{map[string]any{"Id": "id1", "Names": []string{"/x"}, "Labels": map[string]string{hashLabel: f.hash}}})
	case path == "/images/create":
		fmt.Fprint(w, f.pullBody)
	case path == "/build":
		_, _ = io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, f.buildBody)
	case path == "/containers/create":
		var c struct{ Labels map[string]string }
		_ = json.NewDecoder(r.Body).Decode(&c)
		f.mu.Lock()
		f.exists, f.hash = true, c.Labels[hashLabel]
		f.mu.Unlock()
		w.WriteHeader(201)
		fmt.Fprint(w, `{"Id":"id1"}`)
	case strings.HasSuffix(path, "/start"):
		f.mu.Lock()
		f.running, f.dead = true, make(chan struct{})
		f.mu.Unlock()
		w.WriteHeader(204)
	case strings.HasSuffix(path, "/logs"):
		_, _ = w.Write(f.logs)
	case strings.HasSuffix(path, "/wait"):
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		f.mu.Lock()
		dead := f.dead
		f.mu.Unlock()
		select {
		case <-dead:
		case <-r.Context().Done():
		}
		fmt.Fprintf(w, `{"StatusCode":%d}`, f.exit)
	case strings.HasSuffix(path, "/stop"):
		f.kill()
		w.WriteHeader(204)
	case r.Method == "DELETE":
		f.mu.Lock()
		f.exists = false
		f.mu.Unlock()
		w.WriteHeader(204)
	default:
		w.WriteHeader(404)
	}
}

func (f *fakeDocker) kill() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.running {
		f.running = false
		close(f.dead)
	}
}

func (f *fakeDocker) has(s string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == s {
			return true
		}
	}
	return false
}

func docker(t *testing.T, f *fakeDocker) {
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	t.Cleanup(f.kill)
	t.Setenv("DOCKER_HOST", "tcp://"+s.Listener.Addr().String())
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("DOCKER_CERT_PATH", "")
}

func (f *fakeDocker) waitStart() {
	for range 100 {
		f.mu.Lock()
		r := f.running
		f.mu.Unlock()
		if r {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAuditDockerPullError(t *testing.T) {
	f := &fakeDocker{pullBody: `{"errorDetail":{"message":"manifest unknown"},"error":"manifest unknown"}` + "\n"}
	docker(t, f)
	time.AfterFunc(time.Second, f.kill)
	err := New("x", types.Task{Image: "busybox"}, log.New(io.Discard, "", 0), types.Spec{}).Run(t.Context(), io.Discard, io.Discard)
	if err == nil && f.has("POST /containers/create") {
		t.Error("pull stream reported an error; Run went on to create a container and returned nil")
	}
}

func TestAuditDockerBuildError(t *testing.T) {
	d := t.TempDir()
	_ = os.WriteFile(filepath.Join(d, "Dockerfile"), []byte("FROM scratch\nRUN false\n"), 0644)
	f := &fakeDocker{buildBody: `{"errorDetail":{"code":1,"message":"RUN false returned 1"},"error":"RUN false returned 1"}` + "\n"}
	docker(t, f)
	time.AfterFunc(time.Second, f.kill)
	err := New("x", types.Task{Image: d}, log.New(io.Discard, "", 0), types.Spec{}).Run(t.Context(), io.Discard, io.Discard)
	if err == nil && f.has("POST /containers/create") {
		t.Error("build stream reported an error; Run went on to create a container from the old tag and returned nil")
	}
}

func TestAuditDockerNoRebuild(t *testing.T) {
	d := t.TempDir()
	_ = os.WriteFile(filepath.Join(d, "Dockerfile"), []byte("FROM a\n"), 0644)
	f := &fakeDocker{}
	docker(t, f)
	for i := range 2 {
		time.AfterFunc(500*time.Millisecond, f.kill)
		if err := New("x", types.Task{Image: d}, log.New(io.Discard, "", 0), types.Spec{}).Run(t.Context(), io.Discard, io.Discard); err != nil {
			t.Fatal(i, err)
		}
		_ = os.WriteFile(filepath.Join(d, "Dockerfile"), []byte("FROM b\n"), 0644)
	}
	n := 0
	for _, c := range f.calls {
		if c == "POST /build" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("Dockerfile changed between runs, builds=%d", n)
	}
}

func TestAuditDockerSpecEnvChange(t *testing.T) {
	f := &fakeDocker{}
	docker(t, f)
	for _, v := range []string{"1", "2"} {
		time.AfterFunc(500*time.Millisecond, f.kill)
		if err := New("x", types.Task{Image: "busybox"}, log.New(io.Discard, "", 0), types.Spec{Env: types.EnvVars{"A": v}}).Run(t.Context(), io.Discard, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	if !f.has("DELETE /containers/id1") {
		t.Error("workflow env A=1 -> A=2: old container is reused")
	}
}

func TestAuditDockerTTY(t *testing.T) {
	f := &fakeDocker{logs: []byte("hello from a tty\r\n")}
	docker(t, f)
	time.AfterFunc(time.Second, f.kill)
	out, l := &syncBuf{}, &syncBuf{}
	_ = New("x", types.Task{Image: "busybox", TTY: true}, log.New(l, "", 0), types.Spec{}).Run(t.Context(), out, out)
	if !strings.Contains(out.String(), "hello from a tty") {
		t.Errorf("output lost: %q; log: %s", out.String(), l.String())
	}
}

func TestAuditDockerCancelReturnsNil(t *testing.T) {
	f := &fakeDocker{exit: 0}
	docker(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { f.waitStart(); time.Sleep(300 * time.Millisecond); cancel() }()
	err := New("x", types.Task{Image: "busybox"}, log.New(io.Discard, "", 0), types.Spec{}).Run(ctx, io.Discard, io.Discard)
	if err == nil {
		t.Error("cancelled run whose container exits 0 on SIGTERM returns nil, run.go:548 then treats it as succeeded")
	}
}

// Run 1 ended by itself. The restart cancels its ctx, then starts run 2.
func TestAuditDockerOldStopKillsNewRun(t *testing.T) {
	f := &fakeDocker{exit: 1}
	docker(t, f)
	ctx1, cancel1 := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, f.kill)
	task := types.Task{Image: "busybox"}
	_ = New("x", task, log.New(io.Discard, "", 0), types.Spec{}).Run(ctx1, io.Discard, io.Discard)
	f.mu.Lock()
	base := f.lists
	f.onList = func(n int) {
		if n == base+1 { // the list call of the old stop is slow
			f.waitStart()
		}
	}
	f.mu.Unlock()
	cancel1()       // run.go:503
	for range 100 { // let the old stop reach the daemon first
		f.mu.Lock()
		n := f.lists
		f.mu.Unlock()
		if n > base {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	done := make(chan error, 1)
	go func() {
		done <- New("x", task, log.New(io.Discard, "", 0), types.Spec{}).Run(t.Context(), io.Discard, io.Discard)
	}()
	select {
	case err := <-done:
		t.Errorf("new container was stopped by the cancel of the old run: %v; calls %v", err, f.calls)
	case <-time.After(4 * time.Second):
	}
}

func TestAuditMissingVolume(t *testing.T) {
	c := &container{Task: types.Task{VolumeMounts: []types.VolumeMount{{Name: "typo", MountPath: "/data"}}}}
	if b, err := c.createBinds(); err == nil {
		t.Errorf("mount of unknown volume: binds=%v err=nil", b)
	}
}

func kube(t *testing.T, h http.HandlerFunc, manifest string) string {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	d := t.TempDir()
	cfg := fmt.Sprintf(`{apiVersion: v1, kind: Config, current-context: c, contexts: [{name: c, context: {cluster: c, user: u}}], users: [{name: u, user: {}}], clusters: [{name: c, cluster: {server: "%s"}}]}`, s.URL)
	_ = os.WriteFile(filepath.Join(d, "config"), []byte(cfg), 0644)
	_ = os.WriteFile(filepath.Join(d, "m.yaml"), []byte(manifest), 0644)
	t.Setenv("KUBECONFIG", filepath.Join(d, "config"))
	return d
}

const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a, namespace: n}\n"

func kubeHandler(exists bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1":
			fmt.Fprint(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"v1","resources":[{"name":"configmaps","namespaced":true,"kind":"ConfigMap","verbs":["get"]}]}`)
		case strings.HasSuffix(r.URL.Path, "/pods"):
			fmt.Fprint(w, `{"kind":"PodList","apiVersion":"v1","metadata":{"resourceVersion":"1"},"items":[]}`)
		case r.Method == "GET" && exists: // finalizer: the object stays
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"a","namespace":"n"}}`)
		case r.Method == "GET":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		case r.Method == "DELETE":
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
		default:
			_, _ = io.Copy(w, r.Body)
		}
	}
}

func TestAuditK8sControlAndEmptyDoc(t *testing.T) {
	for name, m := range map[string]string{"control": cm, "trailing separator": cm + "\n---\n", "comment only": "# header\n---\n" + cm} {
		d := kube(t, kubeHandler(false), m)
		err := New("x", types.Task{Manifests: types.Strings{"m.yaml"}, WorkingDir: d}, log.New(io.Discard, "", 0), types.Spec{}).Run(t.Context(), io.Discard, io.Discard)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAuditK8sDeleteWaitIgnoresCancel(t *testing.T) {
	d := kube(t, kubeHandler(true), cm)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- New("x", types.Task{Manifests: types.Strings{"m.yaml"}, WorkingDir: d}, log.New(io.Discard, "", 0), types.Spec{}).Run(ctx, io.Discard, io.Discard)
	}()
	time.Sleep(time.Second)
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Error("Run still loops 10s after cancel")
	}
}

func TestAuditK8sCancelReturnsNil(t *testing.T) {
	d := kube(t, kubeHandler(false), cm)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := New("x", types.Task{Manifests: types.Strings{"m.yaml"}, WorkingDir: d, Ports: types.Ports{{ContainerPort: 80, HostPort: 18080}}}, log.New(io.Discard, "", 0), types.Spec{}).Run(ctx, io.Discard, io.Discard)
	if err == nil {
		t.Error("cancelled k8s run returns nil, run.go:548 then treats it as succeeded")
	}
}

func state(pid int) string {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return string(b)
}

func TestAuditDockerIfNotPresent(t *testing.T) {
	f := &fakeDocker{}
	docker(t, f)
	time.AfterFunc(time.Second, f.kill)
	_ = New("x", types.Task{Image: "busybox", ImagePullPolicy: "IfNotPresent"}, log.New(io.Discard, "", 0), types.Spec{}).Run(t.Context(), io.Discard, io.Discard)
	if f.has("POST /images/create") {
		t.Errorf("pulled without a check for a local image: %v", f.calls)
	}
}
