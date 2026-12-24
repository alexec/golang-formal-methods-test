package enginecheck

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var nextPort atomic.Int64

// freePort gives a port below the ephemeral range, so that no outgoing connection takes it before the
// engine does, and never the same one twice.
func freePort(t tb) int {
	nextPort.CompareAndSwap(0, int64(rand.IntN(18000)))
	for i := 0; i < 1000; i++ {
		p := 10000 + int(nextPort.Add(1)%20000)
		if l, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", p)); err == nil {
			l.Close()
			return p
		}
	}
	t.Fatalf("CHECK-SETUP: no free port")
	return 0
}

type node struct {
	Name, Phase, Message string
	Task                 types.Task
}

type graph struct {
	Nodes             map[string]node
	Children, Parents map[string][]string
}

func (w *world) url(p string) string { return fmt.Sprintf("http://localhost:%d%s", w.port, p) }

func (w *world) get(p string) (int, string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, "GET", w.url(p), nil)
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0, "", err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Content-Type"), string(b)
}

func (w *world) dag() (g graph) {
	_, _, b := w.get("/dag")
	_ = json.Unmarshal([]byte(b), &g)
	return
}

func (w *world) phase(n, want string) func() bool {
	return func() bool { return w.dag().Nodes[n].Phase == want }
}

const waitGo = "while [ ! -f go ]; do sleep 0.05; done; "

// TestUI checks the pages of the user interface during a run.
func TestUI(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.port = freePort(t)
	w.add("root", "echo hello; echo world; "+waitGo)
	w.add("child", "exit 3", "root")
	w.add("skipped", "exit 1")
	w.add("unrelated", "exit 1")
	w.add("last", "exit 0", "child", "skipped")
	w.skip = []string{"skipped"}
	w.start("last")
	eventually(t, "root runs", w.phase("root", "running"))
	eventually(t, "skipped is skipped", w.phase("skipped", "skipped"))
	g := w.dag()
	if len(g.Nodes) != 4 || g.Nodes["child"].Phase != "pending" || g.Nodes["last"].Name != "last" ||
		len(g.Parents["last"]) != 2 || len(g.Children["root"]) != 1 || g.Children["root"][0] != "child" ||
		g.Nodes["child"].Task.Sh != "exit 3" {
		t.Fatalf("dag %+v", g)
	}
	if code, ct, body := w.get("/"); code != 200 || !strings.Contains(ct, "text/html") || !strings.Contains(body, "<html") {
		t.Fatalf("/ gave %d %s", code, ct)
	}
	if code, _, _ := w.get("/logs/unrelated"); code != 404 {
		t.Fatalf("log of an unknown task gave %d", code)
	}
	stream := func(p string) (*bufio.Scanner, io.Closer) {
		resp, err := http.Get(w.url(p))
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if ct := resp.Header.Get("Content-Type"); resp.StatusCode != 200 || !strings.Contains(ct, "text/event-stream") {
			t.Fatalf("%s: %d %s", p, resp.StatusCode, ct)
		}
		return bufio.NewScanner(resp.Body), resp.Body
	}
	logs, c1 := stream("/logs/root")
	defer c1.Close()
	var got []string
	stop := time.AfterFunc(hang, func() { c1.Close() })
	for len(got) < 2 && logs.Scan() {
		if d, ok := strings.CutPrefix(logs.Text(), "data: "); ok {
			got = append(got, d)
		}
	}
	stop.Stop()
	if fmt.Sprint(got) != "[hello world]" {
		t.Fatalf("log stream %q", got)
	}
	events, c2 := stream("/events")
	defer c2.Close()
	stop = time.AfterFunc(hang, func() { c2.Close() })
	defer stop.Stop()
	seen := map[string]string{}
	next := func() {
		for events.Scan() {
			if d, ok := strings.CutPrefix(events.Text(), "data: "); ok {
				var n node
				if err := json.Unmarshal([]byte(d), &n); err != nil {
					t.Fatalf("event %q: %v", d, err)
				}
				seen[n.Name] = n.Phase
				return
			}
		}
		t.Fatalf("event stream ended; seen %v", seen)
	}
	for len(seen) < 4 {
		next() // the current state of every node comes first
	}
	if seen["root"] != "running" || seen["skipped"] != "skipped" || seen["child"] != "pending" {
		t.Fatalf("initial events %v", seen)
	}
	w.touch(t, "go")
	for seen["root"] != "succeeded" {
		next()
	}
	if err := w.wait(t); err == nil || !strings.Contains(err.Error(), "child") {
		t.Fatalf("err=%v", err)
	}
}

// TestSlowClient: a browser that does not read its events must not stop the run.
func TestSlowClient(t *testing.T) { // not parallel: it needs many inotify instances
	w := newWorld(t)
	w.port = freePort(t)
	w.add("root", ev("S", "root")+waitGo)
	big := types.EnvVars{"X": strings.Repeat("x", 100000)}
	names := []string{}
	for i := 0; i < 50; i++ {
		n := fmt.Sprintf("n%d", i)
		names = append(names, n)
		w.wf.Tasks[n] = types.Task{Env: big, Mutex: w.id + n, Semaphore: n, Dependencies: []string{"root"}, Log: filepath.Join(w.dir, "log")}
	}
	w.start(names...)
	eventually(t, "root runs", func() bool { return len(w.trace()) > 0 })
	var conn net.Conn
	eventually(t, "the server listens", func() (ok bool) {
		c, err := net.Dial("tcp", fmt.Sprintf("localhost:%d", w.port))
		conn = c
		return err == nil
	})
	defer conn.Close()
	_ = conn.(*net.TCPConn).SetReadBuffer(4096)
	fmt.Fprintf(conn, "GET /events HTTP/1.1\r\nHost: localhost\r\n\r\n")
	time.Sleep(500 * time.Millisecond)
	w.touch(t, "go")
	if err := w.wait(t); err != nil {
		t.Fatalf("%v", err)
	}
}

// TestStalled: a silent task becomes stalled, and output restores the phase it had.
func TestStalled(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"running", "starting"} {
		t.Run(phase, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.port = freePort(t)
			w.add("a", "while [ ! -f out ]; do sleep 0.05; done; echo x; "+waitGo)
			k := w.wf.Tasks["a"]
			k.StalledTimeout = &metav1.Duration{Duration: 1500 * time.Millisecond}
			if phase == "starting" {
				k.Ports = types.Ports{{ContainerPort: uint16(freePort(t))}}
				k.ReadinessProbe = &types.Probe{TCPSocket: &types.TCPSocketAction{Port: k.Ports[0].ContainerPort}, InitialDelaySeconds: 1000}
			}
			w.wf.Tasks["a"] = k
			w.add("child", ev("S", "child"), "a")
			w.start("child")
			eventually(t, "phase "+phase, w.phase("a", phase))
			eventually(t, "phase stalled", w.phase("a", "stalled"))
			if len(w.trace()) > 0 {
				t.Fatalf("child started early")
			}
			w.touch(t, "out")
			eventually(t, "phase restored to "+phase, w.phase("a", phase))
			if phase == "running" {
				w.touch(t, "go")
				if err := w.wait(t); err != nil || count(w.trace(), "S child") != 1 {
					t.Fatalf("err=%v trace=%q", err, w.trace())
				}
				return
			}
			w.cancel()
			_ = w.wait(t)
			if len(w.trace()) > 0 {
				t.Fatalf("child started before its service was ready")
			}
		})
	}
}

// TestReadiness: children of a service start only after enough consecutive good probes.
func TestReadiness(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"http", "tcp"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.add("svc", ev("S", "svc")+"exec sleep 300")
			k := w.wf.Tasks["svc"]
			var hits, atStart atomic.Int64
			probe := &types.Probe{InitialDelaySeconds: 1, PeriodSeconds: 1}
			open := func() {}
			if kind == "http" {
				// bad, good, bad, then good: only the third good answer is the second in a row
				srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
					n := hits.Add(1)
					if r.URL.Path != "/ready" || n == 1 || n == 3 {
						rw.WriteHeader(503)
					}
				}))
				defer srv.Close()
				probe.HTTPGet = &types.HTTPGetAction{Port: uint16(srv.Listener.Addr().(*net.TCPAddr).Port), Path: "/ready"}
				probe.SuccessThreshold = 2
				k.ReadinessProbe = probe
				k.Ports = types.Ports{{ContainerPort: 1}} // without ports the probe is not waited for, see REPORT.md
			} else {
				p := freePort(t)
				k.Ports = types.Ports{{ContainerPort: 1, HostPort: uint16(p)}}
				probe.TCPSocket = &types.TCPSocketAction{Port: uint16(p)}
				k.ReadinessProbe = probe
				open = func() {
					time.Sleep(2500 * time.Millisecond)
					if len(w.trace()) != 1 {
						t.Fatalf("child started before the port opened: %q", w.trace())
					}
					l, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", p))
					if err != nil {
						t.Fatalf("CHECK-SETUP: %v", err)
					}
					t.Cleanup(func() { l.Close() })
				}
			}
			w.wf.Tasks["svc"] = k
			w.add("child", ev("S", "child"), "svc")
			w.start("child")
			eventually(t, "service starts", func() bool { return len(w.trace()) > 0 })
			open()
			eventually(t, "child starts", func() bool { atStart.Store(hits.Load()); return count(w.trace(), "S child") > 0 })
			if err := w.wait(t); err != nil {
				t.Fatalf("%v", err)
			}
			if kind == "http" && atStart.Load() < 5 {
				t.Fatalf("child started after %d probes, want 5", atStart.Load())
			}
			if n := count(w.trace(), "S child"); n != 1 {
				t.Fatalf("child started %d times", n)
			}
		})
	}
}

// TestProbeFailure: a task whose probe fails the set number of times in a row is stopped, and not before.
func TestProbeFailure(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"liveness", "readiness"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			var hits atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if n := hits.Add(1); n != 2 { // bad, good, bad, bad
					rw.WriteHeader(500)
				}
			}))
			defer srv.Close()
			w.add("svc", "echo $$ >pid; "+ev("S", "svc")+"exec sleep 300")
			k := w.wf.Tasks["svc"]
			p := &types.Probe{InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 2, SuccessThreshold: 5,
				HTTPGet: &types.HTTPGetAction{Port: uint16(srv.Listener.Addr().(*net.TCPAddr).Port)}}
			if kind == "liveness" {
				k.LivenessProbe = p
			} else {
				k.ReadinessProbe = p
			}
			w.wf.Tasks["svc"] = k
			w.start("svc")
			eventually(t, "service starts", func() bool { return len(w.trace()) > 0 })
			eventually(t, "service stops", func() bool { return !alive(w.read("pid")) })
			if n := hits.Load(); n < 4 {
				t.Fatalf("stopped after %d probes, want 4", n)
			}
			w.cancel()
			_ = w.wait(t)
		})
	}
}
