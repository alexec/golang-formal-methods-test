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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func logger() *log.Logger { return log.New(io.Discard, "", 0) }

func TestAuditGracefulTerm(t *testing.T) {
	t.Chdir(t.TempDir())
	bad := 0
	for i := 0; i < 20; i++ {
		f := fmt.Sprintf("f%d", i)
		p := New("a", types.Task{Sh: `trap 'sleep 0.3; echo x > ` + f + `; exit 0' TERM; touch r` + f + `; while :; do sleep 0.05; done`}, logger(), types.Spec{})
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			for {
				if _, err := os.Stat("r" + f); err == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			cancel()
		}()
		start := time.Now()
		err := p.Run(ctx, io.Discard, io.Discard)
		if _, e := os.Stat(f); e != nil {
			bad++
			if bad == 1 {
				t.Logf("Run returned %v after %v", err, time.Since(start))
			}
		}
		cancel()
	}
	if bad > 0 {
		t.Errorf("%d/20: the TERM handler (0.3s, grace 3s) did not finish", bad)
	}
}

func TestAuditOrphan(t *testing.T) {
	t.Chdir(t.TempDir())
	p := New("a", types.Task{Sh: `sh -c 'trap "" TERM; echo $$ > pid; i=0; while [ $i -lt 100 ]; do sleep 0.1; i=$((i+1)); done' >/dev/null 2>&1 & while :; do sleep 0.1; done`}, logger(), types.Spec{})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(time.Second); cancel() }()
	err := p.Run(ctx, &bytes.Buffer{}, &bytes.Buffer{})
	time.Sleep(4 * time.Second) // grace is 3s
	b, _ := os.ReadFile("pid")
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid == 0 {
		t.Fatal("no pid")
	}
	if syscall.Kill(pid, 0) == nil {
		t.Errorf("child %d of the group still alive 4s after Run returned (%v)", pid, err)
		syscall.Kill(pid, syscall.SIGKILL) // started by this test
	}
}

// fake docker daemon
type fakeDocker struct {
	mu   sync.Mutex
	reqs []string
	list string
	logs []byte
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Api-Version", "1.47")
	p := r.URL.Path
	switch {
	case strings.HasSuffix(p, "/containers/json"):
		io.WriteString(w, f.list)
	case strings.HasSuffix(p, "/containers/create"):
		var body struct{ Labels map[string]string }
		json.NewDecoder(r.Body).Decode(&body)
		l, _ := json.Marshal([]any{map[string]any{"Id": "id1", "Names": []string{"/a"}, "Labels": body.Labels}})
		if f.list != "[]" {
			w.WriteHeader(409)
			io.WriteString(w, `{"message":"conflict"}`)
			return
		}
		f.list = string(l)
		w.WriteHeader(201)
		io.WriteString(w, `{"Id":"id1"}`)
	case strings.HasSuffix(p, "/logs"):
		w.Write(f.logs)
	case strings.HasSuffix(p, "/wait"):
		io.WriteString(w, `{"StatusCode":0}`)
	case r.Method == "POST" && strings.HasSuffix(p, "/start"):
		w.WriteHeader(204)
	case r.Method == "DELETE":
		f.list = "[]"
		w.WriteHeader(204)
	default:
		io.WriteString(w, `{}`)
	}
}

func (f *fakeDocker) take() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := strings.Join(f.reqs, "\n")
	f.reqs = nil
	return s
}

func docker(t *testing.T) *fakeDocker {
	f := &fakeDocker{list: "[]"}
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	t.Setenv("DOCKER_HOST", strings.Replace(s.URL, "http", "tcp", 1))
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Chdir(t.TempDir())
	return f
}

func TestAuditContainerEnvChange(t *testing.T) {
	f := docker(t)
	run := func(task types.Task) string {
		ctx := context.Background() // not cancelled: no stop request
		if err := New("a", task, logger(), types.Spec{}).Run(ctx, io.Discard, io.Discard); err != nil {
			t.Fatal(err)
		}
		return f.take()
	}
	base := types.Task{Image: "img", ImagePullPolicy: "Never", Env: types.EnvVars{"A": "1"}, Command: types.Strings{"echo", "a b"}}
	run(base)
	ctl := base
	ctl.User = "u"
	if !strings.Contains(run(ctl), "DELETE") {
		t.Fatal("control: a changed user must recreate the container")
	}
	run(base)
	e := base
	e.Env = types.EnvVars{"A": "2"}
	if r := run(e); !strings.Contains(r, "DELETE") {
		t.Errorf("env A=1 -> A=2: old container reused:\n%s", r)
	}
	c := base
	c.Command = types.Strings{"echo", "a", "b"}
	if r := run(c); !strings.Contains(r, "DELETE") {
		t.Errorf(`command [echo "a b"] -> [echo a b]: old container reused`)
	}
}

func TestAuditContainerTTYLogs(t *testing.T) {
	f := docker(t)
	f.logs = []byte("hello from a tty\r\n") // a TTY container's log stream is raw, not multiplexed
	var out, lg bytes.Buffer
	err := New("a", types.Task{Image: "img", ImagePullPolicy: "Never", TTY: true}, log.New(&lg, "", 0), types.Spec{}).Run(context.Background(), &out, &out)
	if !strings.Contains(out.String(), "hello") {
		t.Errorf("tty output lost: out=%q err=%v log=%s", out.String(), err, lg.String())
	}
}

func TestAuditIfNotPresent(t *testing.T) {
	f := docker(t)
	err := New("a", types.Task{Image: "img", ImagePullPolicy: "IfNotPresent"}, logger(), types.Spec{}).Run(context.Background(), io.Discard, io.Discard)
	if r := f.take(); strings.Contains(r, "/images/create") {
		t.Errorf("IfNotPresent pulls without checking for the image (err=%v):\n%s", err, r)
	}
}

func kube(t *testing.T, existing bool) {
	t.Chdir(t.TempDir())
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1":
			io.WriteString(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"v1","resources":[{"name":"configmaps","namespaced":true,"kind":"ConfigMap","verbs":["get"]}]}`)
		case r.URL.Path == "/apis/apps/v1":
			io.WriteString(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"apps/v1","resources":[{"name":"deployments","namespaced":true,"kind":"Deployment","verbs":["get"]}]}`)
		case r.Method == "POST":
			io.Copy(w, r.Body)
		case existing: // deletion blocked by a finalizer: the object stays
			io.WriteString(w, `{"kind":"ConfigMap","apiVersion":"v1","metadata":{"name":"c","namespace":"default"}}`)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		}
	}))
	t.Cleanup(s.Close)
	os.WriteFile("kc", []byte(`{"apiVersion":"v1","kind":"Config","current-context":"x","contexts":[{"name":"x","context":{"cluster":"x","user":"x"}}],"users":[{"name":"x","user":{}}],"clusters":[{"name":"x","cluster":{"server":"`+s.URL+`"}}]}`), 0o600)
	t.Setenv("KUBECONFIG", "kc")
}

const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n"

func TestAuditK8sDeleteWaitIgnoresCancel(t *testing.T) {
	kube(t, true)
	os.WriteFile("m.yaml", []byte(cm), 0o644)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- New("a", types.Task{Manifests: types.Strings{"m.yaml"}}, logger(), types.Spec{}).Run(ctx, io.Discard, io.Discard)
	}()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Error("Run still in the delete-wait loop 5s after ctx was cancelled")
	}
}

func TestAuditK8sEmptyDoc(t *testing.T) {
	for name, y := range map[string]string{"control": cm, "comment-only first doc": "# licence\n---\n" + cm, "trailing separator": cm + "---\n"} {
		kube(t, false)
		os.WriteFile("m.yaml", []byte(y), 0o644)
		if err := New("a", types.Task{Manifests: types.Strings{"m.yaml"}}, logger(), types.Spec{}).Run(context.Background(), io.Discard, io.Discard); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAuditK8sNoLabelsPanics(t *testing.T) {
	kube(t, false)
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()
	os.WriteFile("m.yaml", []byte("apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d}\nspec: {template: {spec: {containers: []}}}\n"), 0o644)
	t.Log(New("a", types.Task{Manifests: types.Strings{"m.yaml"}}, logger(), types.Spec{}).Run(context.Background(), io.Discard, io.Discard))
}

func TestAuditSharedCommandRace(t *testing.T) {
	var c types.Strings
	json.Unmarshal([]byte(`["sh","-c","true"]`), &c) // len 3, cap 4
	task := types.Task{Command: c, Args: types.Strings{"x"}}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ { // e.g. one hook task used by two tasks
		wg.Go(func() { New("h", task, logger(), types.Spec{}).Run(context.Background(), io.Discard, io.Discard) })
	}
	wg.Wait()
}
