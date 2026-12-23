//dir: internal/proc

package proc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// Two containers that start together must each get their own environment.
func TestC29ContainersKeepTheirOwnEnv(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("shared.env", []byte("A=1\nB=2\nC=3\nD=4\nE=5\n"), 0644); err != nil {
		t.Fatal(err)
	}
	docker := c29Start(t)
	pulling, release := make(chan struct{}), make(chan struct{})
	docker.onPull = func(image string) {
		if strings.HasSuffix(image, "one") {
			close(pulling)
			<-release
		}
	}
	const wf = `{"envfile":["shared.env"],"tasks":{
		"zero":{"image":"zero","env":{"ROLE":"zero"}},
		"one":{"image":"one","env":{"ROLE":"one"}},
		"two":{"image":"two","env":{"ROLE":"two"}}}}`
	c29Run(t, "zero", wf)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c29Run(t, "one", wf)
	}()
	<-pulling
	c29Run(t, "two", wf)
	close(release)
	<-done
	for _, name := range []string{"one", "two"} {
		if env := docker.get(name).config.Env; !slices.Contains(env, "ROLE="+name) {
			t.Errorf("container %s has env %q", name, env)
		}
	}
}

// c29FakeDocker is a small Docker API server that keeps containers in memory.
type c29FakeDocker struct {
	mu         sync.Mutex
	containers map[string]c29Container
	created    chan string
	onPull     func(image string)
}

type c29Container struct {
	id     string
	config struct {
		Env        []string
		Cmd        []string
		Entrypoint []string
		Labels     map[string]string
	}
}

func c29Start(t *testing.T) *c29FakeDocker {
	f := &c29FakeDocker{containers: map[string]c29Container{}, created: make(chan string, 100)}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("DOCKER_CERT_PATH", "")
	t.Setenv("DOCKER_API_VERSION", "")
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	return f
}

func (f *c29FakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1.") {
		path = path[1+strings.Index(path[1:], "/"):]
	}
	w.Header().Set("Api-Version", "1.43")
	w.Header().Set("Content-Type", "application/json")
	switch {
	case path == "/_ping":
	case path == "/info":
		fmt.Fprint(w, "{}")
	case path == "/images/create":
		if f.onPull != nil {
			f.onPull(r.URL.Query().Get("fromImage"))
		}
		fmt.Fprint(w, "{}")
	case path == "/containers/json":
		f.mu.Lock()
		defer f.mu.Unlock()
		list := []map[string]any{}
		for name, c := range f.containers {
			list = append(list, map[string]any{"Id": c.id, "Names": []string{"/" + name}, "Labels": c.config.Labels})
		}
		_ = json.NewEncoder(w).Encode(list)
	case path == "/containers/create":
		name := r.URL.Query().Get("name")
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.containers[name]; ok {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"message":"name in use"}`)
			return
		}
		c := c29Container{id: "id-" + name}
		_ = json.NewDecoder(r.Body).Decode(&c.config)
		f.containers[name] = c
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"Id": c.id})
		f.created <- name
	case r.Method == http.MethodDelete:
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.containers, strings.TrimPrefix(path, "/containers/id-"))
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(path, "/wait"):
		fmt.Fprint(w, `{"StatusCode":0}`)
	case strings.HasSuffix(path, "/logs"):
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *c29FakeDocker) get(name string) c29Container {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.containers[name]
}

func c29Run(t *testing.T, name, workflow string) {
	t.Helper()
	var wf types.Workflow
	if err := json.Unmarshal([]byte(workflow), &wf); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p := New(name, wf.Tasks[name], log.New(io.Discard, "", 0), types.Spec(wf))
	if err := p.Run(ctx, io.Discard, io.Discard); err != nil {
		t.Errorf("run %s: %v", name, err)
	}
}
