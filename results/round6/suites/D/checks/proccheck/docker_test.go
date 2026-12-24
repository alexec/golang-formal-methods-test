package proccheck

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/docker/docker/pkg/stdcopy"
	"github.com/kitproj/kit/internal/proc"
	"github.com/kitproj/kit/internal/types"
	"pgregory.net/rapid"
)

type cont struct {
	id, name string
	body     map[string]any
	labels   map[string]string
}

// fakeDocker is a small stateful Docker API.
type fakeDocker struct {
	mu      sync.Mutex
	conts   []*cont
	nextID  int
	calls   []string // create, remove, pull, build, start, stop
	exit    int
	block   chan struct{} // if set, a container runs until it is stopped
	stopArg string
	pull    string
	build   string
}

var version = regexp.MustCompile(`^/v[0-9.]+`)

func (f *fakeDocker) find(key string) *cont {
	for _, c := range f.conts {
		if c.id == key || c.name == key {
			return c
		}
	}
	return nil
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := version.ReplaceAllString(r.URL.Path, "")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	gone := func() { reply(404, map[string]string{"message": "No such container"}) }
	f.mu.Lock()
	defer f.mu.Unlock()
	call := func(s string) { f.calls = append(f.calls, s) }
	switch {
	case path == "/_ping":
		w.Header().Set("Api-Version", "1.47")
		w.WriteHeader(200)
	case path == "/info":
		reply(200, map[string]any{"IndexServerAddress": "https://index.docker.io/v1/"})
	case path == "/containers/json":
		list := []any{}
		for _, c := range f.conts {
			list = append(list, map[string]any{"Id": c.id, "Names": []string{"/" + c.name}, "Labels": c.labels})
		}
		reply(200, list)
	case path == "/images/create":
		call("pull")
		f.pull = r.URL.Query().Get("fromImage") + ":" + r.URL.Query().Get("tag")
		_, _ = io.WriteString(w, "{}\n")
	case path == "/build":
		_, _ = io.Copy(io.Discard, r.Body)
		call("build")
		f.build = r.URL.Query().Get("t")
		reply(200, map[string]string{"stream": "ok"})
	case path == "/containers/create":
		name := r.URL.Query().Get("name")
		if f.find(name) != nil {
			reply(409, map[string]string{"message": "Conflict"})
			return
		}
		c := &cont{name: name, body: map[string]any{}, labels: map[string]string{}}
		_ = json.NewDecoder(r.Body).Decode(&c.body)
		if l, ok := c.body["Labels"].(map[string]any); ok {
			for k, v := range l {
				c.labels[k] = fmt.Sprint(v)
			}
		}
		f.nextID++
		c.id = fmt.Sprintf("id%d", f.nextID)
		f.conts = append(f.conts, c)
		call("create")
		reply(201, map[string]any{"Id": c.id})
	case len(parts) >= 2 && parts[0] == "containers":
		c := f.find(parts[1])
		if c == nil {
			gone()
			return
		}
		op := ""
		if len(parts) > 2 {
			op = parts[2]
		}
		switch {
		case r.Method == "DELETE":
			call("remove")
			for i, x := range f.conts {
				if x == c {
					f.conts = append(f.conts[:i:i], f.conts[i+1:]...)
					break
				}
			}
			w.WriteHeader(204)
		case op == "start":
			call("start")
			w.WriteHeader(204)
		case op == "stop":
			call("stop")
			f.stopArg = r.URL.Query().Get("t")
			if f.block != nil {
				close(f.block)
				f.block = nil
			}
			w.WriteHeader(204)
		case op == "logs":
			_, _ = stdcopy.NewStdWriter(w, stdcopy.Stdout).Write([]byte("to-out\n"))
			_, _ = stdcopy.NewStdWriter(w, stdcopy.Stderr).Write([]byte("to-err\n"))
		case op == "wait":
			if b := f.block; b != nil {
				f.mu.Unlock()
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
				select {
				case <-b:
				case <-r.Context().Done():
				}
				f.mu.Lock()
				_ = json.NewEncoder(w).Encode(map[string]any{"StatusCode": f.exit})
				return
			}
			reply(200, map[string]any{"StatusCode": f.exit})
		default:
			reply(501, map[string]string{"message": "not faked"})
		}
	default:
		reply(501, map[string]string{"message": "not faked"})
	}
}

func (f *fakeDocker) take() (calls []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls, f.calls = f.calls, nil
	return
}

func has(xs []string, s string) (n int) {
	for _, x := range xs {
		if x == s {
			n++
		}
	}
	return
}

func (f *fakeDocker) get(name string) *cont {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.find(name)
}

func strs(v any) []string {
	out := []string{}
	l, _ := v.([]any)
	for _, x := range l {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

func sorted(x []string) []string { x = append([]string{}, x...); sort.Strings(x); return x }

func fake(t *testing.T) *fakeDocker {
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	t.Setenv("DOCKER_API_VERSION", "")
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("DOCKER_CERT_PATH", "")
	f := &fakeDocker{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+srv.Listener.Addr().String())
	return f
}

func TestContainer(t *testing.T) {
	f := fake(t)
	base := t.TempDir()
	if os.MkdirAll(filepath.Join(base, "img"), 0o755) != nil ||
		os.WriteFile(filepath.Join(base, "img", "Dockerfile"), []byte("FROM scratch\n"), 0o644) != nil {
		t.Fatal("CHECK-SETUP: cannot write")
	}
	n := 0
	word := rapid.StringMatching(`[a-z]{1,5}`)
	begin := time.Now()
	rapid.Check(t, func(t *rapid.T) {
		if time.Since(begin) > 30*time.Second {
			return // slow machine: fewer cases
		}
		n++
		name := fmt.Sprintf("c%d", n)
		k := types.Task{Image: "alpine:3", User: word.Draw(t, "user"), WorkingDir: "/" + word.Draw(t, "wd"),
			Args: rapid.SliceOfN(word, 0, 2).Draw(t, "args"), Env: types.EnvVars{"T": word.Draw(t, "tenv")},
			ImagePullPolicy: rapid.SampledFrom([]string{"", "Always", "Never"}).Draw(t, "ipp")}
		entry := []string{}
		switch rapid.IntRange(0, 2).Draw(t, "cmd") {
		case 0:
			k.Command = types.Strings{"a", "b"}
			entry = k.Command
		case 1:
			k.Sh = "x y"
			entry = []string{"sh", "-c", "x y"}
		}
		build := rapid.IntRange(0, 3).Draw(t, "build") == 0
		if build {
			k.Image = filepath.Join(base, "img")
		}
		abs := "/data/" + word.Draw(t, "vol")
		spec := types.Spec{Env: types.EnvVars{"S": "1"}, Volumes: []types.Volume{{Name: "v", HostPath: types.HostPath{Path: abs}}, {Name: "unused", HostPath: types.HostPath{Path: "/u"}}}}
		binds := []string{}
		if rapid.Bool().Draw(t, "mount") {
			k.VolumeMounts = []types.VolumeMount{{Name: "v", MountPath: "/mnt"}}
			binds = append(binds, abs+":/mnt")
		}
		wantPorts := map[string]string{}
		for _, c := range rapid.SliceOfNDistinct(rapid.Uint16Range(1, 9999), 0, 2, rapid.ID[uint16]).Draw(t, "ports") {
			h := rapid.SampledFrom([]uint16{0, c, 12345}).Draw(t, "hp")
			k.Ports = append(k.Ports, types.Port{ContainerPort: c, HostPort: h})
			if h == 0 {
				h = c
			}
			wantPorts[fmt.Sprintf("%d/tcp", c)] = fmt.Sprint(h)
		}
		f.mu.Lock()
		f.exit = rapid.SampledFrom([]int{0, 0, 1, 137}).Draw(t, "exit")
		exit := f.exit
		f.mu.Unlock()
		f.take()

		out, errOut, err := run(name, k, spec)
		calls := f.take()
		if (err != nil) != (exit != 0) {
			t.Fatalf("exit code %d gave err=%v (calls %v)", exit, err, calls)
		}
		if out2 := strings.TrimPrefix(out, "{}\n"); !strings.HasSuffix(out2, "to-out\n") || errOut != "to-err\n" {
			t.Fatalf("stdout %q stderr %q", out, errOut)
		}
		wantPull := !build && k.ImagePullPolicy != "Never"
		if (has(calls, "pull") > 0) != wantPull || (has(calls, "build") > 0) != build || has(calls, "create") != 1 || has(calls, "start") != 1 {
			t.Fatalf("policy %q build %v: calls %v", k.ImagePullPolicy, build, calls)
		}
		c := f.get(name)
		if c == nil {
			t.Fatalf("no container named %q", name)
		}
		b := c.body
		img := k.Image
		if build {
			img = name
			if !strings.HasPrefix(f.build, name) {
				t.Fatalf("built tag %q", f.build)
			}
		}
		if b["Image"] != img || b["User"] != k.User || b["WorkingDir"] != k.WorkingDir {
			t.Fatalf("container %v for task %+v", b, k)
		}
		if got := strs(b["Entrypoint"]); !reflect.DeepEqual(got, append([]string{}, entry...)) {
			t.Fatalf("entrypoint %q want %q", got, entry)
		}
		if got := strs(b["Cmd"]); !reflect.DeepEqual(got, append([]string{}, k.Args...)) {
			t.Fatalf("cmd %q want %q", got, k.Args)
		}
		if got := sorted(strs(b["Env"])); !reflect.DeepEqual(got, sorted([]string{"S=1", "T=" + k.Env["T"]})) {
			t.Fatalf("env %q", got)
		}
		hc, _ := b["HostConfig"].(map[string]any)
		if got := strs(hc["Binds"]); !reflect.DeepEqual(got, binds) {
			t.Fatalf("binds %q want %q", got, binds)
		}
		pb, _ := hc["PortBindings"].(map[string]any)
		ep, _ := b["ExposedPorts"].(map[string]any)
		if len(pb) != len(wantPorts) || len(ep) != len(wantPorts) {
			t.Fatalf("ports %v %v want %v", pb, ep, wantPorts)
		}
		for p, h := range wantPorts {
			l, _ := pb[p].([]any)
			if len(l) != 1 || l[0].(map[string]any)["HostPort"] != h {
				t.Fatalf("binding %s: %v want %s", p, l, h)
			}
		}
		// the same task again: the container is kept
		if _, _, err := run(name, k, spec); (err != nil) != (exit != 0) {
			t.Fatalf("second run: %v", err)
		}
		if calls = f.take(); has(calls, "remove")+has(calls, "pull")+has(calls, "build")+has(calls, "create") > 0 || has(calls, "start") != 1 {
			t.Fatalf("unchanged task: calls %v", calls)
		}
		if f.get(name) != c {
			t.Fatal("unchanged container was replaced")
		}
		// a changed task: the container is replaced
		k.User += "z"
		if _, _, err := run(name, k, spec); (err != nil) != (exit != 0) {
			t.Fatalf("third run: %v", err)
		}
		if calls = f.take(); has(calls, "remove") != 1 || has(calls, "create") != 1 {
			t.Fatalf("changed task: calls %v", calls)
		}
		if d := f.get(name); d == nil || d == c || d.body["User"] != k.User {
			t.Fatalf("changed container was not replaced")
		}
	})
}

func TestContainerStop(t *testing.T) {
	f := fake(t)
	for _, grace := range []int32{0, 7} {
		f.mu.Lock()
		f.block = make(chan struct{})
		f.mu.Unlock()
		f.take()
		spec := types.Spec{TerminationGracePeriodSeconds: &grace}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			done <- proc.New("web", types.Task{Image: "alpine", ImagePullPolicy: "Never"}, quiet(), spec).Run(ctx, io.Discard, io.Discard)
		}()
		started := false
		for end := time.Now().Add(hang); !started && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			f.mu.Lock()
			started = has(f.calls, "start") > 0
			f.mu.Unlock()
		}
		if !started {
			t.Fatal("container did not start")
		}
		time.Sleep(300 * time.Millisecond)
		if len(done) > 0 {
			t.Fatalf("returned while the container runs: %v", <-done)
		}
		cancel()
		select {
		case <-done:
		case <-time.After(hang):
			t.Fatal("container was not stopped")
		}
		f.mu.Lock()
		arg := f.stopArg
		f.mu.Unlock()
		if arg != fmt.Sprint(grace) {
			t.Fatalf("stop timeout %q want %d", arg, grace)
		}
	}
}
