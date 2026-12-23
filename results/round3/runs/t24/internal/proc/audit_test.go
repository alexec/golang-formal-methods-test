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
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// fakeDocker implements the few endpoints that container.Run uses, for one container "c".
type fakeDocker struct {
	mu        sync.Mutex
	calls     []string
	exists    bool
	running   bool
	labels    map[string]string
	env       []string
	runFor    time.Duration
	stopDelay time.Duration
	rawLogs   string // TTY style, not multiplexed
	stopc     chan struct{}
	buildBody string
}

func (f *fakeDocker) rec(s string) { f.calls = append(f.calls, s) }

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if strings.HasPrefix(p, "/v1.") {
		p = p[1+strings.Index(p[1:], "/"):]
	}
	w.Header().Set("Api-Version", "1.43")
	w.Header().Set("Content-Type", "application/json")
	switch {
	case p == "/_ping":
	case p == "/info":
		io.WriteString(w, `{}`)
	case p == "/containers/json":
		f.mu.Lock()
		defer f.mu.Unlock()
		if !f.exists {
			io.WriteString(w, `[]`)
			return
		}
		json.NewEncoder(w).Encode([]any{map[string]any{"Id": "id1", "Names": []string{"/c"}, "Labels": f.labels}})
	case p == "/images/create":
		f.mu.Lock()
		f.rec("pull")
		f.mu.Unlock()
		io.WriteString(w, "{}\n")
	case p == "/build":
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, f.buildBody)
	case p == "/containers/create":
		var b struct {
			Env    []string
			Labels map[string]string
		}
		json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.exists {
			f.rec("create:conflict")
			w.WriteHeader(409)
			io.WriteString(w, `{"message":"conflict"}`)
			return
		}
		f.rec("create")
		f.exists, f.labels, f.env = true, b.Labels, b.Env
		w.WriteHeader(201)
		io.WriteString(w, `{"Id":"id1"}`)
	case strings.HasSuffix(p, "/start"):
		f.mu.Lock()
		defer f.mu.Unlock()
		f.rec("start")
		f.running = true
		c := make(chan struct{})
		f.stopc = c
		time.AfterFunc(f.runFor, func() { f.halt(c) })
		w.WriteHeader(204)
	case strings.HasSuffix(p, "/logs"):
		f.mu.Lock()
		c := f.stopc
		f.mu.Unlock()
		if f.rawLogs != "" {
			io.WriteString(w, f.rawLogs)
		} else {
			h := make([]byte, 8)
			h[0] = 1
			binary.BigEndian.PutUint32(h[4:], 3)
			w.Write(append(h, "hi\n"...))
		}
		w.(http.Flusher).Flush()
		select {
		case <-c:
		case <-r.Context().Done():
		}
	case strings.HasSuffix(p, "/wait"):
		f.mu.Lock()
		c := f.stopc
		f.mu.Unlock()
		<-c
		io.WriteString(w, `{"StatusCode":0}`)
	case strings.HasSuffix(p, "/stop"):
		time.Sleep(f.stopDelay)
		f.mu.Lock()
		f.rec(fmt.Sprintf("stop(running=%v)", f.running))
		c := f.stopc
		f.mu.Unlock()
		f.halt(c)
		w.WriteHeader(204)
	default:
		if r.Method == "DELETE" {
			f.mu.Lock()
			f.rec("remove")
			f.exists = false
			f.mu.Unlock()
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(404)
		io.WriteString(w, `{"message":"nf"}`)
	}
}

func (f *fakeDocker) halt(c chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	select {
	case <-c:
	default:
		close(c)
		if c == f.stopc {
			f.running = false
		}
	}
}

func startDocker(t *testing.T, f *fakeDocker) {
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+s.Listener.Addr().String())
	t.Setenv("DOCKER_CONFIG", t.TempDir())
}

func runC(t *testing.T, ctx context.Context, task types.Task, spec types.Spec) (string, error) {
	var out bytes.Buffer
	err := New("c", task, log.New(io.Discard, "", 0), spec).Run(ctx, &out, &out)
	return out.String(), err
}

func TestAudit_ContainerStopFromOldRunHitsNewRun(t *testing.T) {
	f := &fakeDocker{runFor: 200 * time.Millisecond, stopDelay: 100 * time.Millisecond}
	startDocker(t, f)
	ctx1, cancel1 := context.WithCancel(context.Background())
	runC(t, ctx1, types.Task{Image: "alpine"}, types.Spec{})
	cancel1() // what restart() does before it queues the next run
	f.runFor = 3 * time.Second
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	st := time.Now()
	runC(t, ctx2, types.Task{Image: "alpine"}, types.Spec{})
	t.Logf("calls=%v second run took %s", f.calls, time.Since(st))
	if time.Since(st) < 2*time.Second {
		t.Error("old run's stop stopped the new run")
	}
}

func TestAudit_ContainerSpecEnvChangeIgnored(t *testing.T) {
	f := &fakeDocker{runFor: 50 * time.Millisecond}
	startDocker(t, f)
	for _, v := range []string{"1", "2"} {
		ctx, cancel := context.WithCancel(context.Background())
		runC(t, ctx, types.Task{Image: "alpine"}, types.Spec{Env: types.EnvVars{"V": v}})
		cancel()
		time.Sleep(100 * time.Millisecond)
	}
	t.Logf("calls=%v env=%v", f.calls, f.env)
	if f.env[0] != "V=2" {
		t.Error("container still has the old workflow env")
	}
}

func TestAudit_ContainerTTY(t *testing.T) {
	f := &fakeDocker{runFor: 50 * time.Millisecond, rawLogs: "hello from tty\r\n"}
	startDocker(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out, err := runC(t, ctx, types.Task{Image: "alpine", TTY: true, ImagePullPolicy: "Never"}, types.Spec{})
	if !strings.Contains(out, "hello") {
		t.Errorf("tty output lost: out=%q err=%v", out, err)
	}
}

func TestAudit_ContainerBuildErrorIgnored(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "Dockerfile"), []byte("FROM scratch\nRUN false\n"), 0o644)
	f := &fakeDocker{runFor: 50 * time.Millisecond, buildBody: `{"errorDetail":{"code":1,"message":"RUN false failed"},"error":"RUN false failed"}` + "\n"}
	startDocker(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := runC(t, ctx, types.Task{Image: d}, types.Spec{})
	t.Logf("calls=%v err=%v", f.calls, err)
	if err == nil {
		t.Error("failed build ignored; container created from whatever image has the tag")
	}
}

func TestAudit_ContainerIfNotPresent(t *testing.T) {
	f := &fakeDocker{runFor: 50 * time.Millisecond}
	startDocker(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runC(t, ctx, types.Task{Image: "alpine", ImagePullPolicy: "IfNotPresent"}, types.Spec{})
	t.Logf("calls=%v", f.calls) // never inspects the local image
}

func kube(t *testing.T, manifest string) (types.Task, func() int) {
	var mu sync.Mutex
	gets := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1":
			io.WriteString(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"v1","resources":[{"name":"configmaps","namespaced":true,"kind":"ConfigMap","verbs":["get"]}]}`)
		case r.URL.Path == "/apis/apps/v1":
			io.WriteString(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"apps/v1","resources":[{"name":"deployments","namespaced":true,"kind":"Deployment","verbs":["get"]}]}`)
		case strings.Contains(r.URL.Path, "/configmaps"):
			mu.Lock()
			gets++
			mu.Unlock()
			io.WriteString(w, `{"kind":"ConfigMap","apiVersion":"v1","metadata":{"name":"x","namespace":"default","finalizers":["a/b"]}}`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		}
	}))
	t.Cleanup(s.Close)
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "m.yaml"), []byte(manifest), 0o644)
	kc := filepath.Join(d, "kubeconfig")
	os.WriteFile(kc, []byte(fmt.Sprintf("apiVersion: v1\nkind: Config\nclusters: [{name: a, cluster: {server: '%s'}}]\ncontexts: [{name: a, context: {cluster: a, user: a}}]\nusers: [{name: a, user: {}}]\ncurrent-context: a\n", s.URL)), 0o644)
	t.Setenv("KUBECONFIG", kc)
	return types.Task{Manifests: types.Strings{filepath.Join(d, "m.yaml")}}, func() int { mu.Lock(); defer mu.Unlock(); return gets }
}

func TestAudit_K8sDeleteWaitIgnoresCancel(t *testing.T) {
	task, gets := kube(t, "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: x}\n")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := runC(t, ctx, task, types.Spec{}); done <- err }()
	time.Sleep(1500 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		t.Log(err)
	case <-time.After(6 * time.Second):
		t.Errorf("Run still loops 6s after cancel (configmap requests: %d)", gets())
	}
}

func TestAudit_K8sMatchExpressionsPanics(t *testing.T) {
	task, _ := kube(t, "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d}\nspec:\n  selector:\n    matchExpressions: [{key: app, operator: Exists}]\n  template:\n    metadata: {labels: {app: d}}\n")
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()
	_, err := runC(t, context.Background(), task, types.Spec{})
	t.Log(err)
}

func TestAudit_K8sEmptyDocument(t *testing.T) {
	for _, m := range []string{
		"apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d}\nspec:\n  selector: {matchLabels: {app: d}}\n  template:\n    metadata: {labels: {app: d}}\n",
		"# a comment\n---\napiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d}\nspec:\n  selector: {matchLabels: {app: d}}\n  template:\n    metadata: {labels: {app: d}}\n",
	} {
		task, _ := kube(t, m)
		_, err := runC(t, context.Background(), task, types.Spec{})
		t.Logf("%.12q => %v", m, err) // the fake answers 404 to the create
	}
}
