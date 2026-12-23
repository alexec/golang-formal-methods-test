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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// A changed env value must reach the container on the next run.
func TestC21ChangedEnvValueRecreatesContainer(t *testing.T) {
	docker := c21Start(t)
	c21Run(t, "app", `{"tasks":{"app":{"image":"app","imagePullPolicy":"Never","env":{"LEVEL":"info"}}}}`)
	c21Run(t, "app", `{"tasks":{"app":{"image":"app","imagePullPolicy":"Never","env":{"LEVEL":"debug"}}}}`)
	if env := docker.get("app").config.Env; len(env) != 1 || env[0] != "LEVEL=debug" {
		t.Fatalf("container env is %q", env)
	}
}

// c21FakeDocker is a small Docker API server that keeps containers in memory.
type c21FakeDocker struct {
	mu         sync.Mutex
	containers map[string]c21Container
	created    chan string
	onPull     func(image string)
}

type c21Container struct {
	id     string
	config struct {
		Env        []string
		Cmd        []string
		Entrypoint []string
		Labels     map[string]string
	}
}

func c21Start(t *testing.T) *c21FakeDocker {
	f := &c21FakeDocker{containers: map[string]c21Container{}, created: make(chan string, 100)}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("DOCKER_CERT_PATH", "")
	t.Setenv("DOCKER_API_VERSION", "")
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	return f
}

func (f *c21FakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		c := c21Container{id: "id-" + name}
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

func (f *c21FakeDocker) get(name string) c21Container {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.containers[name]
}

func c21Run(t *testing.T, name, workflow string) {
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
