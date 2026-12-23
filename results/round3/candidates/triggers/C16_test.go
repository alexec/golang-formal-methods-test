//dir: internal

package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// c16docker is a Docker API with one container. The container exits with
// code 0 when it is stopped. The second start exits by itself.
type c16docker struct {
	mu     sync.Mutex
	name   string
	labels map[string]string
	starts int
	exited chan struct{}
}

func (d *c16docker) exit() {
	select {
	case <-d.exited:
	default:
		close(d.exited)
	}
}

func (d *c16docker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := regexp.MustCompile(`^/v[0-9.]+`).ReplaceAllString(r.URL.Path, "")
	w.Header().Set("Api-Version", "1.43")
	w.Header().Set("Content-Type", "application/json")
	d.mu.Lock()
	exited := d.exited
	defer d.mu.Unlock()
	switch {
	case path == "/_ping":
	case path == "/containers/json":
		list := []map[string]any{}
		if d.name != "" {
			list = append(list, map[string]any{"Id": "abc", "Names": []string{"/" + d.name}, "Labels": d.labels})
		}
		_ = json.NewEncoder(w).Encode(list)
	case path == "/containers/create":
		var body struct{ Labels map[string]string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		d.name, d.labels = r.URL.Query().Get("name"), body.Labels
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"Id":"abc"}`))
	case strings.HasSuffix(path, "/start"):
		d.starts++
		d.exited = make(chan struct{})
		if d.starts > 1 {
			time.AfterFunc(300*time.Millisecond, func() {
				d.mu.Lock()
				defer d.mu.Unlock()
				d.exit()
			})
		}
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(path, "/stop"):
		d.exit()
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(path, "/logs"), strings.HasSuffix(path, "/wait"):
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		d.mu.Unlock()
		select {
		case <-exited:
		case <-r.Context().Done():
		}
		d.mu.Lock()
		if strings.HasSuffix(path, "/wait") {
			_, _ = w.Write([]byte(`{"StatusCode":0}`))
		}
	default:
		http.Error(w, `{"message":"unexpected request"}`, http.StatusNotFound)
	}
}

// A file change cancels a container job, which stops cleanly with exit code 0.
// Only the run that completed may start the onSuccess hook.
func TestC16HookOfCancelledRun(t *testing.T) {
	t.Chdir(t.TempDir())
	docker := &c16docker{exited: make(chan struct{})}
	server := httptest.NewServer(docker)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(server.URL, "http://"))
	if err := os.WriteFile("src", []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	wf := &types.Workflow{Tasks: types.Tasks{
		"build":  {Image: "c16", ImagePullPolicy: "Never", Watch: types.Strings{"src"}, Lifecycle: &types.Lifecycle{OnSuccess: "deploy"}},
		"deploy": {Sh: "echo x >> deploys"},
	}}
	out, done, stop := c16start(t, wf, "build")
	defer func() {
		server.CloseClientConnections()
		server.Close()
	}()
	starts := func() int {
		docker.mu.Lock()
		defer docker.mu.Unlock()
		return docker.starts
	}
	for end := time.Now().Add(5 * time.Second); starts() < 1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the container did not start\n%s", out)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if err := os.WriteFile("src", []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	case <-time.After(15 * time.Second):
		stop()
		t.Fatalf("kit did not exit\n%s", out)
	}
	if n := c16runs("deploys"); n != 1 || starts() != 2 {
		t.Fatalf("deploy ran %d times, want 1 (container starts: %d)\n%s", n, starts(), out)
	}
}

type c16buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c16buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c16buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c16start runs the tasks in a new directory. stop cancels the run and waits.
func c16start(t *testing.T, wf *types.Workflow, names ...string) (out *c16buf, done chan error, stop func()) {
	t.Helper()
	out = &c16buf{}
	ctx, cancel := context.WithCancel(context.Background())
	done = make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(out, "", 0), wf, names, nil)
	}()
	stop = func() {
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Fatalf("no shutdown\n%s", out)
		}
	}
	return out, done, stop
}

func c16runs(file string) int {
	data, _ := os.ReadFile(file)
	return strings.Count(string(data), "\n")
}
