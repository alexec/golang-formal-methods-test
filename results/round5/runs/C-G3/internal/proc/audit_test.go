package proc

// Audit tests. Each asserts the EXPECTED behaviour, so a FAIL confirms a defect.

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

	"github.com/kitproj/kit/internal/types"
)

func i32(i int32) *int32 { return &i }

// H1: a cancelled host process must get SIGTERM and the grace period.
func TestAuditHostGracefulStop(t *testing.T) {
	dir := t.TempDir()
	h := &host{log: log.New(io.Discard, "", 0), spec: types.Spec{TerminationGracePeriodSeconds: i32(3)},
		Task: types.Task{WorkingDir: dir, Command: types.Strings{"sh", "-c",
			`trap 'sleep 0.3; echo clean > cleaned; exit 0' TERM; echo r > ready; while :; do sleep 0.05; done`}}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- h.Run(ctx, io.Discard, io.Discard) }()
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
		if time.Since(start) > 5*time.Second {
			t.Fatal("not ready")
		}
	}
	start = time.Now()
	cancel()
	err := <-done
	el := time.Since(start)
	time.Sleep(600 * time.Millisecond)
	if _, serr := os.Stat(filepath.Join(dir, "cleaned")); serr != nil {
		t.Errorf("TERM handler did not complete: Run returned %v after %v (grace 3s)", err, el)
	}
}

// H2: a job whose shell exits 0 but leaves a background child holding stdout.
func TestAuditHostBackgroundChild(t *testing.T) {
	h := &host{log: log.New(io.Discard, "", 0), spec: types.Spec{TerminationGracePeriodSeconds: i32(1)},
		Task: types.Task{Sh: "sleep 4 & exit 0"}}
	if err := h.Run(context.Background(), io.Discard, io.Discard); err != nil {
		t.Errorf("exit code 0 reported as failure: %v", err)
	}
}

type fakeDocker struct {
	mu         sync.Mutex
	calls      []string
	lists      int
	exists     bool
	hash       string
	failList   int // fail the nth list
	delayList  int // delay the nth list
	buildBody  string
	logBody    []byte
	waitDelay  time.Duration
	createConf bool
}

func (f *fakeDocker) add(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *fakeDocker) got() string  { f.mu.Lock(); defer f.mu.Unlock(); return strings.Join(f.calls, ",") }
func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Api-Version", "1.43")
	w.Header().Set("Content-Type", "application/json")
	p := r.URL.Path
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 0))
	switch {
	case strings.HasSuffix(p, "/_ping"):
		fmt.Fprint(w, "OK")
	case strings.HasSuffix(p, "/containers/json"):
		f.mu.Lock()
		f.lists++
		n := f.lists
		f.mu.Unlock()
		if n == f.delayList {
			time.Sleep(700 * time.Millisecond)
		}
		if n == f.failList {
			f.add("list500")
			w.WriteHeader(500)
			fmt.Fprint(w, `{"message":"transient"}`)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.exists {
			fmt.Fprintf(w, `[{"Id":"old","Names":["/a"],"Labels":{"kit.hash":%q}}]`, f.hash)
		} else {
			fmt.Fprint(w, `[]`)
		}
	case strings.HasSuffix(p, "/containers/create"):
		var b struct{ Labels map[string]string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		ex := f.exists
		if !ex {
			f.exists, f.hash = true, b.Labels["kit.hash"]
		}
		f.mu.Unlock()
		if ex {
			f.add("create409")
			w.WriteHeader(409)
			fmt.Fprint(w, `{"message":"name in use"}`)
			return
		}
		f.add("create")
		w.WriteHeader(201)
		fmt.Fprint(w, `{"Id":"old"}`)
	case strings.HasSuffix(p, "/build"):
		f.add("build")
		fmt.Fprint(w, f.buildBody)
	case strings.HasSuffix(p, "/start"):
		f.add("start")
		w.WriteHeader(204)
	case strings.HasSuffix(p, "/stop"):
		f.add("stop")
		w.WriteHeader(204)
	case strings.HasSuffix(p, "/logs"):
		_, _ = w.Write(f.logBody)
	case strings.HasSuffix(p, "/wait"):
		time.Sleep(f.waitDelay)
		fmt.Fprint(w, `{"StatusCode":0}`)
	case r.Method == "DELETE":
		f.add("remove")
		f.mu.Lock()
		f.exists = false
		f.mu.Unlock()
		w.WriteHeader(204)
	default:
		f.add("?" + p)
		w.WriteHeader(404)
		fmt.Fprint(w, `{"message":"nope"}`)
	}
}

func dockerd(t *testing.T, f *fakeDocker) {
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+s.Listener.Addr().String())
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("DOCKER_CERT_PATH", "")
	t.Setenv("DOCKER_API_VERSION", "")
}

func runC(t *testing.T, ctx context.Context, spec types.Spec, task types.Task) (string, string, error) {
	var out, lg bytes.Buffer
	c := &container{name: "a", log: log.New(&lg, "", 0), spec: spec, Task: task}
	err := c.Run(ctx, &out, &out)
	return out.String(), lg.String(), err
}

// C1: SA4006/ineffassign, container.go:62.
func TestAuditContainerListError(t *testing.T) {
	f := &fakeDocker{exists: true, hash: "stale", failList: 1}
	dockerd(t, f)
	_, _, err := runC(t, context.Background(), types.Spec{}, types.Task{Image: "x", ImagePullPolicy: "Never"})
	if err == nil {
		t.Errorf("list error swallowed; stale container (hash %q) started; calls=%s", f.hash, f.got())
	}
}

// C2: errchkjson, container.go:46.
func TestAuditContainerHashIgnoresSpecEnv(t *testing.T) {
	f := &fakeDocker{}
	dockerd(t, f)
	task := types.Task{Image: "x", ImagePullPolicy: "Never"}
	_, _, err1 := runC(t, context.Background(), types.Spec{Env: types.EnvVars{"A": "1"}}, task)
	_, _, err2 := runC(t, context.Background(), types.Spec{Env: types.EnvVars{"A": "2"}}, task)
	if !strings.Contains(f.got(), "remove") {
		t.Errorf("workflow env A=1 -> A=2 did not recreate the container; calls=%s errs=%v %v", f.got(), err1, err2)
	}
}

// C3: errcheck, container.go:92.
func TestAuditContainerBuildError(t *testing.T) {
	f := &fakeDocker{buildBody: `{"stream":"Step 1"}` + "\n" + `{"errorDetail":{"message":"RUN false: exit 1"},"error":"RUN false: exit 1"}` + "\n"}
	dockerd(t, f)
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\nRUN false\n"), 0o644)
	_, _, err := runC(t, context.Background(), types.Spec{}, types.Task{Image: dir})
	if err == nil {
		t.Errorf("failed build treated as success; calls=%s", f.got())
	}
}

// C4: gosec G118, container.go:190. Old run ended by itself; its late stop hits the next run.
func TestAuditContainerLateStop(t *testing.T) {
	f := &fakeDocker{delayList: 3} // lists 1,2 = first run; 3 = stop() of first run
	dockerd(t, f)
	task := types.Task{Image: "x", ImagePullPolicy: "Never"}
	ctx1, cancel1 := context.WithCancel(context.Background())
	_, _, err := runC(t, ctx1, types.Spec{}, task)
	if err != nil {
		t.Fatal(err)
	}
	cancel1() // what restart() does before it queues the task again
	time.Sleep(100 * time.Millisecond)
	f.mu.Lock()
	f.waitDelay = time.Second
	f.mu.Unlock()
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	_, _, err = runC(t, ctx2, types.Spec{}, task)
	if ctx2.Err() == nil && strings.Contains(f.got(), "start,stop") {
		t.Errorf("container of run 2 was stopped by run 1; calls=%s err=%v", f.got(), err)
	}
}

// C5: errcheck, container.go:205. TTY logs are raw, not multiplexed.
func TestAuditContainerTTYLogs(t *testing.T) {
	f := &fakeDocker{logBody: []byte("hello from tty\r\n")}
	dockerd(t, f)
	out, lg, _ := runC(t, context.Background(), types.Spec{}, types.Task{Image: "x", ImagePullPolicy: "Never", TTY: true})
	if !strings.Contains(out, "hello") {
		t.Errorf("TTY output lost: out=%q log=%q", out, lg)
	}
}

func kube(t *testing.T, h http.HandlerFunc) {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	p := filepath.Join(t.TempDir(), "kc")
	_ = os.WriteFile(p, []byte(`apiVersion: v1
kind: Config
clusters: [{name: c, cluster: {server: "`+s.URL+`"}}]
contexts: [{name: c, context: {cluster: c, user: u}}]
users: [{name: u, user: {}}]
current-context: c
`), 0o600)
	t.Setenv("KUBECONFIG", p)
}

func api(gets *int, mu *sync.Mutex) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1" || r.URL.Path == "/apis/apps/v1":
			gv := "v1"
			if strings.Contains(r.URL.Path, "apps") {
				gv = "apps/v1"
			}
			fmt.Fprintf(w, `{"kind":"APIResourceList","groupVersion":%q,"resources":[{"name":"configmaps","namespaced":true,"kind":"ConfigMap"},{"name":"deployments","namespaced":true,"kind":"Deployment"}]}`, gv)
		case r.Method == "GET" && gets != nil:
			mu.Lock()
			*gets++
			mu.Unlock()
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"m","namespace":"default","finalizers":["x/y"]}}`)
		case r.Method == "GET":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		case r.Method == "DELETE":
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
		default:
			b, _ := io.ReadAll(r.Body)
			w.WriteHeader(201)
			_, _ = w.Write(b)
		}
	}
}

func runK(t *testing.T, ctx context.Context, yaml string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PANIC: %v", r)
		}
	}()
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "m.yaml"), []byte(yaml), 0o644)
	k := &k8s{name: "a", log: log.New(io.Discard, "", 0), Task: types.Task{WorkingDir: dir, Manifests: types.Strings{"m.yaml"}}}
	return k.Run(ctx, io.Discard, io.Discard)
}

const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: m\n"

// K1: modernize stringsseq, kubernetes.go:139.
func TestAuditK8sTrailingSeparator(t *testing.T) {
	kube(t, api(nil, nil))
	if err := runK(t, context.Background(), cm); err != nil {
		t.Fatalf("control: %v", err)
	}
	if err := runK(t, context.Background(), cm+"---\n"); err != nil {
		t.Errorf("trailing document separator: %v", err)
	}
	if err := runK(t, context.Background(), cm+"--- \n"+strings.Replace(cm, "name: m", "name: n", 1)); err != nil {
		t.Errorf("separator with trailing space: %v", err)
	}
}

// K2: wait-for-delete loop must stop on cancel (kubernetes.go:242).
func TestAuditK8sDeleteWaitCancel(t *testing.T) {
	var n int
	var mu sync.Mutex
	kube(t, api(&n, &mu))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runK(t, ctx, cm) }()
	time.Sleep(1500 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Errorf("Run still looping 5s after cancel")
	}
}

// K3: nil map write (kubernetes.go:203).
func TestAuditK8sNoTemplateLabels(t *testing.T) {
	kube(t, api(nil, nil))
	err := runK(t, context.Background(), "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: d\nspec:\n  selector:\n    matchLabels: {a: b}\n  template:\n    spec: {}\n")
	if err != nil && strings.HasPrefix(err.Error(), "PANIC") {
		t.Errorf("%v", err)
	}
}

// K4: documents after a "--- " or CRLF separator are dropped without an error.
func TestAuditK8sSeparatorVariants(t *testing.T) {
	second := strings.Replace(cm, "name: m", "name: n", 1)
	for name, y := range map[string]string{"plain": cm + "---\n" + second, "trailing space": cm + "--- \n" + second, "comment": cm + "--- # two\n" + second,
		"crlf": strings.ReplaceAll(cm+"---\n"+second, "\n", "\r\n")} {
		var mu sync.Mutex
		posts := 0
		h := api(nil, nil)
		kube(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "POST" {
				mu.Lock()
				posts++
				mu.Unlock()
			}
			h(w, r)
		})
		if err := runK(t, context.Background(), y); err == nil && posts != 2 {
			t.Errorf("%s: 2 documents, %d created, no error", name, posts)
		}
	}
}
