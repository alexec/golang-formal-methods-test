package proccheck

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/proc"
	"github.com/kitproj/kit/internal/types"
	"pgregory.net/rapid"
	"sigs.k8s.io/yaml"
)

type kind struct {
	gv, kind, res string
	namespaced    bool
}

var kinds = []kind{
	{"v1", "Namespace", "namespaces", false}, {"v1", "ServiceAccount", "serviceaccounts", true},
	{"v1", "ConfigMap", "configmaps", true}, {"v1", "Secret", "secrets", true},
	{"v1", "Service", "services", true}, {"v1", "Pod", "pods", true},
	{"apps/v1", "Deployment", "deployments", true}, {"apps/v1", "StatefulSet", "statefulsets", true},
	{"apiextensions.k8s.io/v1", "CustomResourceDefinition", "customresourcedefinitions", false},
	{"example.com/v1", "Widget", "widgets", true},
}

// before[a] lists the kinds that need a to exist first.
var before = map[string][]string{
	"Namespace":                {"ServiceAccount", "ConfigMap", "Secret", "Service", "Pod", "Deployment", "StatefulSet", "Widget"},
	"ServiceAccount":           {"Pod", "Deployment", "StatefulSet"},
	"ConfigMap":                {"Pod", "Deployment", "StatefulSet"},
	"Secret":                   {"Pod", "Deployment", "StatefulSet"},
	"CustomResourceDefinition": {"Widget"},
}

// fakeKube is a small stateful Kubernetes API.
type fakeKube struct {
	mu    sync.Mutex
	objs  map[string]map[string]any
	calls []string // "POST <path>/<name>", "DELETE ..."
	pods  []any
	query []string
}

func (f *fakeKube) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	notFound := func() {
		reply(404, map[string]any{"kind": "Status", "apiVersion": "v1", "status": "Failure", "reason": "NotFound", "code": 404})
	}
	path := strings.Trim(r.URL.Path, "/")
	gv := strings.TrimPrefix(strings.TrimPrefix(path, "apis/"), "api/")
	var res []any
	for _, k := range kinds {
		if k.gv == gv {
			res = append(res, map[string]any{"name": k.res, "kind": k.kind, "namespaced": k.namespaced, "verbs": []string{"get", "create", "delete"}})
		}
	}
	if res != nil {
		reply(200, map[string]any{"kind": "APIResourceList", "apiVersion": "v1", "groupVersion": gv, "resources": res})
		return
	}
	if path == "api/v1/pods" {
		if r.URL.Query().Get("watch") != "" {
			w.Header().Set("Content-Type", "application/json")
			w.(http.Flusher).Flush()
			f.mu.Unlock()
			<-r.Context().Done()
			f.mu.Lock()
			return
		}
		f.query = append(f.query, r.URL.Query().Get("labelSelector"))
		reply(200, map[string]any{"kind": "PodList", "apiVersion": "v1", "metadata": map[string]any{"resourceVersion": "1"}, "items": f.pods})
		return
	}
	if strings.HasSuffix(path, "/log") {
		_, _ = fmt.Fprintf(w, "log of %s %s\n", path, r.URL.Query().Get("container"))
		return
	}
	switch r.Method {
	case "GET":
		if o := f.objs[path]; o != nil {
			reply(200, o)
			return
		}
		notFound()
	case "POST":
		var o map[string]any
		_ = json.NewDecoder(r.Body).Decode(&o)
		m, _ := o["metadata"].(map[string]any)
		key := path + "/" + fmt.Sprint(m["name"])
		f.calls = append(f.calls, "POST "+key)
		f.objs[key] = o
		reply(201, o)
	case "DELETE":
		f.calls = append(f.calls, "DELETE "+path)
		if f.objs[path] == nil {
			notFound()
			return
		}
		delete(f.objs, path)
		reply(200, map[string]any{"kind": "Status", "apiVersion": "v1", "status": "Success"})
	default:
		reply(405, map[string]any{"kind": "Status", "apiVersion": "v1", "status": "Failure", "code": 405})
	}
}

func (f *fakeKube) take() (c []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, f.calls = f.calls, nil
	return
}

func kube(t *testing.T) *fakeKube {
	f := &fakeKube{objs: map[string]map[string]any{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	p := filepath.Join(t.TempDir(), "config")
	cfg := fmt.Sprintf(`{"apiVersion":"v1","kind":"Config","current-context":"c","clusters":[{"name":"k","cluster":{"server":%q}}],"users":[{"name":"u","user":{}}],"contexts":[{"name":"c","context":{"cluster":"k","user":"u","namespace":"ctxns"}}]}`, srv.URL)
	if err := os.WriteFile(p, []byte(cfg), 0o600); err != nil {
		t.Fatalf("CHECK-SETUP: %v", err)
	}
	t.Setenv("KUBECONFIG", p)
	t.Setenv("NO_PROXY", "*")
	return f
}

func dig(o any, keys ...string) any {
	for _, k := range keys {
		m, _ := o.(map[string]any)
		o = m[k]
	}
	return o
}

func TestManifests(t *testing.T) {
	f := kube(t)
	base := t.TempDir()
	n := 0
	begin := time.Now()
	rapid.Check(t, func(t *rapid.T) {
		if time.Since(begin) > 30*time.Second {
			return // slow machine: fewer cases
		}
		n++
		dir := filepath.Join(base, fmt.Sprint(n))
		if err := os.MkdirAll(filepath.Join(dir, "m/sub"), 0o755); err != nil {
			t.Fatalf("CHECK-SETUP: %v", err)
		}
		f.mu.Lock()
		f.objs = map[string]map[string]any{}
		f.calls = nil
		f.mu.Unlock()
		k := types.Task{WorkingDir: dir, Manifests: types.Strings{"m"}, Namespace: rapid.SampledFrom([]string{"", "taskns"}).Draw(t, "ns")}
		defNS := "ctxns"
		if k.Namespace != "" {
			defNS = k.Namespace
		}
		type want struct {
			kind
			name, key string
			pos       int
		}
		var all []want
		var docs []map[string]any
		for i := rapid.IntRange(1, 7).Draw(t, "docs"); i > 0; i-- {
			kd := rapid.SampledFrom(kinds).Draw(t, "kind")
			name := fmt.Sprintf("o%d", i)
			meta := map[string]any{"name": name, "labels": map[string]any{"mine": "yes"}}
			ns := defNS
			if kd.namespaced && rapid.Bool().Draw(t, "explicit") {
				ns = "own"
				meta["namespace"] = ns
			}
			d := map[string]any{"apiVersion": kd.gv, "kind": kd.kind, "metadata": meta}
			if kd.gv == "apps/v1" {
				d["spec"] = map[string]any{"replicas": 1, "selector": map[string]any{"matchLabels": map[string]any{"app": "x"}},
					"template": map[string]any{"metadata": map[string]any{"labels": map[string]any{"app": "x"}}}}
			}
			key := "apis/" + kd.gv
			if kd.gv == "v1" {
				key = "api/v1"
			}
			if kd.namespaced {
				key += "/namespaces/" + ns
			}
			all = append(all, want{kind: kd, name: name, key: key + "/" + kd.res + "/" + name})
			docs = append(docs, d)
		}
		file := rapid.SampledFrom([]string{"m/a.yaml", "m/a.yml", "m/sub/a.yaml"}).Draw(t, "file")
		write := func() {
			var ys []string
			for _, d := range docs {
				y, _ := yaml.Marshal(d)
				ys = append(ys, string(y))
			}
			if os.WriteFile(filepath.Join(dir, file), []byte(strings.Join(ys, "\n---\n")), 0o644) != nil ||
				os.WriteFile(filepath.Join(dir, "m/README.txt"), []byte("not: [yaml"), 0o644) != nil {
				t.Fatalf("CHECK-SETUP: cannot write")
			}
		}
		write()
		if _, _, err := run("app", k, types.Spec{}); err != nil {
			t.Fatalf("%v", err)
		}
		calls := f.take()
		if len(calls) != len(all) {
			t.Fatalf("%d objects, calls %q", len(all), calls)
		}
		for i := range all {
			x := &all[i]
			if x.pos = slices.Index(calls, "POST "+x.key); x.pos < 0 {
				t.Fatalf("%s not created: %q", x.key, calls)
			}
			f.mu.Lock()
			o := f.objs[x.key]
			f.mu.Unlock()
			if dig(o, "metadata", "labels", "kit.kitproj.github.com/name") != "app" || dig(o, "metadata", "labels", "mine") != "yes" {
				t.Fatalf("labels of %v", o)
			}
			if x.gv == "apps/v1" {
				for _, p := range [][]string{{"spec", "selector", "matchLabels"}, {"spec", "template", "metadata", "labels"}} {
					if dig(dig(o, p...), "kit.kitproj.github.com/name") != "app" || dig(dig(o, p...), "app") != "x" {
						t.Fatalf("%v of %v", p, o)
					}
				}
			}
		}
		for _, a := range all {
			for _, b := range all {
				if slices.Contains(before[a.kind.kind], b.kind.kind) && a.pos > b.pos {
					t.Fatalf("%s was created before %s: %q", b.kind.kind, a.kind.kind, calls)
				}
			}
		}
		// unchanged: nothing is written
		if _, _, err := run("app", k, types.Spec{}); err != nil {
			t.Fatalf("%v", err)
		}
		if calls = f.take(); len(calls) > 0 {
			t.Fatalf("unchanged manifests: calls %q", calls)
		}
		// one changed object: only that one is replaced
		i := rapid.IntRange(0, len(docs)-1).Draw(t, "changed")
		dig(docs[i], "metadata", "labels").(map[string]any)["mine"] = "changed"
		write()
		if _, _, err := run("app", k, types.Spec{}); err != nil {
			t.Fatalf("%v", err)
		}
		if calls = f.take(); !slices.Equal(calls, []string{"DELETE " + all[i].key, "POST " + all[i].key}) {
			t.Fatalf("changed %s: calls %q", all[i].key, calls)
		}
	})
}

type lockedBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestPods: with ports, the runner follows the logs of its running containers until it is cancelled.
func TestPods(t *testing.T) {
	f := kube(t)
	dir := t.TempDir()
	if os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n"), 0o644) != nil {
		t.Fatal("CHECK-SETUP: cannot write")
	}
	state := func(n, s string) any {
		return map[string]any{"name": n, "state": map[string]any{s: map[string]any{}}}
	}
	for i := 0; i < 10; i++ {
		f.pods = append(f.pods, map[string]any{"metadata": map[string]any{"name": fmt.Sprintf("p%d", i), "namespace": "ns", "resourceVersion": "1"},
			"spec":   map[string]any{"containers": []any{map[string]any{"name": "up"}, map[string]any{"name": "down"}}},
			"status": map[string]any{"containerStatuses": []any{state("up", "running"), state("down", "waiting")}}})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &lockedBuf{}
	done := make(chan error, 1)
	k := types.Task{WorkingDir: dir, Manifests: types.Strings{"a.yaml"}, Ports: types.Ports{{ContainerPort: 1}}}
	go func() { done <- proc.New("app", k, quiet(), types.Spec{}).Run(ctx, out, out) }()
	ok := func() bool {
		for i := 0; i < 10; i++ {
			if !strings.Contains(out.String(), fmt.Sprintf("log of api/v1/namespaces/ns/pods/p%d/log up", i)) {
				return false
			}
		}
		return true
	}
	for end := time.Now().Add(hang); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) || len(done) > 0 {
			t.Fatalf("pod logs missing (returned: %v): %s", len(done) > 0, out)
		}
	}
	if strings.Contains(out.String(), "down") {
		t.Fatalf("logs of a container that is not running: %s", out)
	}
	f.mu.Lock()
	q := append([]string{}, f.query...)
	f.mu.Unlock()
	if len(q) == 0 || q[0] != "kit.kitproj.github.com/name=app" {
		t.Fatalf("pod selector %q", q)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(hang):
		t.Fatal("did not return after cancel")
	}
}
