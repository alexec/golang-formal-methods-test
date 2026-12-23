package internal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kitproj/kit/internal/types"
	"sigs.k8s.io/yaml"
)

// Every test asserts the EXPECTED behaviour, so a FAIL is evidence of a defect.

type safeBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *safeBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type run struct {
	t      *testing.T
	out    *safeBuf
	cancel context.CancelFunc
	done   chan error
	start  time.Time
}

func start(t *testing.T, spec string, tasks ...string) *run {
	t.Helper()
	t.Chdir(t.TempDir())
	return startHere(t, spec, tasks...)
}

func startHere(t *testing.T, spec string, tasks ...string) *run {
	t.Helper()
	wf := &types.Workflow{}
	if err := yaml.Unmarshal([]byte(spec), wf); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{t: t, out: &safeBuf{}, cancel: cancel, done: make(chan error, 1), start: time.Now()}
	go func() {
		r.done <- RunSubgraph(ctx, cancel, 0, false, log.New(r.out, "", log.Lmicroseconds), wf, tasks, nil)
	}()
	t.Cleanup(cancel)
	return r
}

// wait returns the error, and false if the workflow did not finish in d.
func (r *run) wait(d time.Duration) (error, bool) {
	select {
	case err := <-r.done:
		return err, true
	case <-time.After(d):
		return nil, false
	}
}

func (r *run) stop() error {
	r.cancel()
	err, ok := r.wait(10 * time.Second)
	if !ok {
		r.t.Errorf("did not shut down in 10s")
	}
	return err
}

func trace() string { b, _ := os.ReadFile("trace"); return string(b) }

func waitTrace(s string, d time.Duration) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if strings.Contains(trace(), s) {
			return true
		}
	}
	return false
}

func (r *run) dump() { r.t.Logf("trace:\n%s\nlog:\n%s", trace(), r.out) }

func TestBaselineChain(t *testing.T) {
	r := start(t, `{tasks: {a: {sh: "echo a >> trace"}, b: {sh: "echo b >> trace", dependencies: [a]}}}`, "b")
	if err, ok := r.wait(5 * time.Second); err != nil || !ok || trace() != "a\nb\n" {
		r.dump()
		t.Fatal(err, ok)
	}
}

// c depends on a (service) and b (job); b depends on a. a dies while b runs.
func TestReducedEdgeIgnoresFailedService(t *testing.T) {
	r := start(t, `
tasks:
  a: {type: Service, sh: "echo a-up >> trace; sleep 0.5; echo a-down >> trace; exit 1"}
  b: {sh: "sleep 1.2; echo b-done >> trace", dependencies: [a]}
  c: {sh: "echo c-start >> trace", dependencies: [a, b]}`, "c")
	waitTrace("c-start", 2500*time.Millisecond)
	tr := trace()
	r.stop()
	if strings.Contains(tr, "c-start") && strings.Count(tr, "a-up") == 1 {
		r.dump()
		t.Fatal("c started while its declared dependency a was failed")
	}
}

func TestStalledFromIsStale(t *testing.T) {
	n := &TaskNode{Phase: "starting"}
	n.markStalled(time.Second)
	n.setStatus("running", "readiness probe succeeded")
	n.unstall() // first output after readiness
	if n.Phase != "running" {
		t.Errorf("ready service went back to %q", n.Phase)
	}
	n = &TaskNode{Phase: "running"}
	n.markStalled(time.Second)
	n.setStatus("succeeded", "")
	n.unstall()
	if n.Phase != "succeeded" {
		t.Errorf("succeeded job went back to %q", n.Phase)
	}
}

func TestStalledJobWithHookNeverFinishes(t *testing.T) {
	r := start(t, `
tasks:
  hook: {sh: "echo hook output"}
  a: {sh: "sleep 0.6", stalledTimeout: 200ms, lifecycle: {onSuccess: hook}}
  b: {sh: "echo b >> trace", dependencies: [a]}`, "b")
	if _, ok := r.wait(4 * time.Second); !ok {
		r.stop()
		r.dump()
		t.Fatal("workflow hangs: b never ran")
	}
}

func TestHookWithSameMutexDeadlocks(t *testing.T) {
	r := start(t, `
tasks:
  hook: {sh: "echo hook >> trace", mutex: m}
  a: {sh: "echo a >> trace", mutex: m, lifecycle: {onSuccess: hook}}`, "a")
	if _, ok := r.wait(4 * time.Second); !ok {
		r.cancel()
		_, ok = r.wait(3 * time.Second)
		r.dump()
		t.Fatalf("workflow hangs; finished after cancel: %v", ok)
	}
}

func TestHookIgnoresSemaphore(t *testing.T) {
	r := start(t, `
semaphores: {s: 1}
tasks:
  hook: {sh: "echo hook >> trace", semaphore: s}
  a: {sh: "true", lifecycle: {onSuccess: hook}}
  b: {sh: "echo b-start >> trace; sleep 1; echo b-end >> trace", semaphore: s}`, "a", "b")
	r.wait(5 * time.Second)
	if strings.Contains(trace(), "b-start\nhook\nb-end") {
		r.dump()
		t.Fatal("hook ran inside the semaphore section of b")
	}
}

func TestDiamondWithHookRunsChildTwice(t *testing.T) {
	r := start(t, `
tasks:
  hook: {sh: "sleep 1.5"}
  a: {sh: "true", lifecycle: {onSuccess: hook}}
  b: {sh: "sleep 0.5"}
  c: {sh: "echo c-start >> trace; sleep 2; echo c-end >> trace", dependencies: [a, b]}`, "c")
	r.wait(8 * time.Second)
	if n := strings.Count(trace(), "c-start"); n != 1 {
		r.dump()
		t.Fatalf("c started %d times", n)
	}
}

func TestAlwaysJobChild(t *testing.T) {
	r := start(t, `
tasks:
  a: {sh: "echo a >> trace", restartPolicy: Always}
  b: {sh: "echo b >> trace", dependencies: [a]}`, "b")
	_, ok := r.wait(8 * time.Second)
	d := time.Since(r.start)
	r.cancel()
	if !ok || d > 2*time.Second {
		r.dump()
		t.Fatalf("finished=%v after %v", ok, d)
	}
}

func TestLivenessFailureRestarts(t *testing.T) {
	r := start(t, `
tasks:
  a: {sh: "echo up >> trace; sleep 30", livenessProbe: {tcpSocket: {port: 1}, initialDelaySeconds: 1, periodSeconds: 1, failureThreshold: 1}}`, "a")
	time.Sleep(6500 * time.Millisecond)
	n := strings.Count(trace(), "up")
	r.stop()
	if n < 2 {
		r.dump()
		t.Fatalf("started %d times in 6.5s, expected a restart", n)
	}
}

func TestReadinessProbeWithoutPorts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	port := strings.Split(srv.URL, ":")[2]
	r := start(t, `
tasks:
  a: {sh: "sleep 30", readinessProbe: "http://localhost:`+port+`/?initialDelay=2s&period=1s"}
  b: {type: Service, sh: "echo b-start >> trace; sleep 30", dependencies: [a]}`, "b")
	time.Sleep(time.Second)
	early := trace()
	time.Sleep(2 * time.Second)
	all := trace()
	r.stop()
	if early != "" || strings.Count(all, "b-start") != 1 {
		r.dump()
		t.Fatalf("b before the first probe: %q; in total: %q", early, all)
	}
}

func TestDevNullLog(t *testing.T) {
	r := start(t, `{tasks: {a: {sh: "echo hi", log: /dev/null}}}`, "a")
	if err, _ := r.wait(5 * time.Second); err != nil {
		r.dump()
		t.Fatal(err)
	}
}

func TestGracefulTermination(t *testing.T) {
	r := start(t, `
tasks:
  a: {type: Service, sh: "trap 'sleep 0.2; echo graceful >> trace; exit 0' TERM; echo up >> trace; while true; do sleep 0.05; done"}`, "a")
	waitTrace("up", 3*time.Second)
	r.stop()
	time.Sleep(500 * time.Millisecond)
	if !strings.Contains(trace(), "graceful") {
		r.dump()
		t.Fatal("SIGTERM handler did not finish: killed at once in spite of the 3s grace period")
	}
}

func TestSurvivorAfterShutdown(t *testing.T) {
	r := start(t, `
tasks:
  a: {type: Service, sh: "sh -c 'trap \"\" TERM; echo up >> trace; while true; do echo tick > alive; sleep 0.05; done' >/dev/null 2>&1 & wait"}`, "a")
	waitTrace("up", 3*time.Second)
	time.Sleep(200 * time.Millisecond)
	r.stop()
	os.Remove("alive")
	time.Sleep(400 * time.Millisecond)
	if _, err := os.Stat("alive"); err == nil {
		t.Error("group member still runs after RunSubgraph returned; kit's exit would drop the pending SIGKILL")
	}
	time.Sleep(3500 * time.Millisecond) // let the in-process SIGKILL clean up
}

func TestSemaphoreWaitCancelledIsNotFailure(t *testing.T) {
	r := start(t, `
semaphores: {s: 1}
tasks:
  hook: {sh: "echo graph-failure-hook >> trace"}
  a: {sh: "sleep 30", semaphore: s}
  b: {sh: "sleep 30", semaphore: s}
lifecycle: {onFailure: hook}`, "a", "b")
	time.Sleep(500 * time.Millisecond)
	if err := r.stop(); err != nil {
		r.dump()
		t.Fatalf("interrupt reported as %v", err)
	}
}

func TestSemaphoreWaitRerunKillsGraph(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("src", nil, 0644)
	r := startHere(t, `
semaphores: {s: 1}
tasks:
  a: {sh: "echo a >> trace; sleep 2; echo a-end >> trace", semaphore: s}
  b: {sh: "sleep 0.3; echo b >> trace", semaphore: s, watch: [src], dependencies: [c]}
  c: {sh: "sleep 0.3"}`, "a", "b")
	time.Sleep(800 * time.Millisecond)
	os.WriteFile("src", []byte("x"), 0644)
	if err, ok := r.wait(6 * time.Second); err != nil || !ok || !strings.Contains(trace(), "a-end") || !strings.Contains(trace(), "b\n") {
		r.dump()
		t.Fatalf("err=%v finished=%v", err, ok)
	}
}

func TestServiceNeverRestartIsKilled(t *testing.T) {
	r := start(t, `{tasks: {a: {type: Service, restartPolicy: Never, sh: "sleep 2; echo served >> trace"}}}`, "a")
	r.wait(5 * time.Second)
	if trace() == "" {
		r.dump()
		t.Fatalf("kit exited after %v and killed the running service", time.Since(r.start))
	}
}

func TestPrintedPort(t *testing.T) {
	srv := httptest.NewServer(nil)
	defer srv.Close()
	port := strings.Split(srv.URL, ":")[2]
	r := start(t, `{tasks: {a: {sh: "sleep 30", ports: `+port+`, readinessProbe: "tcp://localhost:`+port+`?period=1s"}}}`, "a")
	time.Sleep(1500 * time.Millisecond)
	r.stop()
	if !strings.Contains(r.out.String(), "- a: http://localhost:"+port) {
		r.dump()
		t.Fatal("wrong URL printed")
	}
}

const watchSpec = `{tasks: {a: {type: Service, sh: "echo run >> ../trace-w; sleep 30", watch: [%s]}}}`

func runs() int { b, _ := os.ReadFile("../trace-w"); return strings.Count(string(b), "run") }

func watchTest(t *testing.T, watch string, prep, change func()) {
	root := t.TempDir()
	os.Mkdir(root+"/w", 0755)
	t.Chdir(root + "/w")
	prep()
	r := startHere(t, fmt.Sprintf(watchSpec, watch), "a")
	time.Sleep(500 * time.Millisecond)
	change()
	r.stop()
}

func TestWatchAtomicReplace(t *testing.T) {
	watchTest(t, "f", func() { os.WriteFile("f", nil, 0644) }, func() {
		os.WriteFile("f.tmp", []byte("1"), 0644)
		os.Rename("f.tmp", "f")
		time.Sleep(600 * time.Millisecond)
		n1 := runs()
		os.WriteFile("f", []byte("2"), 0644)
		time.Sleep(600 * time.Millisecond)
		if n1 != 2 || runs() != 3 {
			t.Errorf("runs after rename: %d (want 2), after the next write: %d (want 3)", n1, runs())
		}
	})
}

func TestWatchDelete(t *testing.T) {
	watchTest(t, "d", func() { os.Mkdir("d", 0755); os.WriteFile("d/f", nil, 0644) }, func() {
		os.Remove("d/f")
		time.Sleep(600 * time.Millisecond)
		if runs() != 2 {
			t.Errorf("runs after delete: %d, want 2", runs())
		}
	})
}

func TestWatchNewDirectoryDebounced(t *testing.T) {
	watchTest(t, "d", func() { os.Mkdir("d", 0755) }, func() {
		os.Mkdir("d/new", 0755)
		os.WriteFile("d/other", []byte("x"), 0644)
		time.Sleep(600 * time.Millisecond)
		n1 := runs()
		os.WriteFile("d/new/f", []byte("x"), 0644)
		time.Sleep(600 * time.Millisecond)
		if runs() != n1+1 {
			t.Errorf("a file in the new directory did not cause a run: %d -> %d", n1, runs())
		}
	})
}

func TestWatchNestedNewDirectory(t *testing.T) {
	watchTest(t, "d", func() { os.Mkdir("d", 0755) }, func() {
		os.MkdirAll("d/x/y", 0755)
		time.Sleep(600 * time.Millisecond)
		n1 := runs()
		os.WriteFile("d/x/y/f", []byte("x"), 0644)
		time.Sleep(600 * time.Millisecond)
		if runs() != n1+1 {
			t.Errorf("a file in d/x/y did not cause a run: %d -> %d", n1, runs())
		}
	})
}

func TestWatchDotLoops(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(root+"/w", 0755)
	t.Chdir(root + "/w")
	r := startHere(t, `{tasks: {a: {type: Service, sh: "echo run >> ../trace-w; echo hello; sleep 30", watch: ["."]}}}`, "a")
	time.Sleep(2 * time.Second)
	n := runs()
	r.stop()
	if n != 1 {
		t.Fatalf("%d runs in 2s without any source change", n)
	}
}

func TestLowercaseServiceType(t *testing.T) {
	r := start(t, `{tasks: {a: {type: service, sh: "echo up >> trace; exit 1"}}}`, "a")
	if err, ok := r.wait(2 * time.Second); ok {
		r.dump()
		t.Fatalf("type: service (as documented) is not treated as a service: %v", err)
	}
	r.stop()
}

func TestContainerWorkingDirWatch(t *testing.T) {
	t.Chdir(t.TempDir())
	os.Mkdir("src", 0755)
	r := startHere(t, `{tasks: {a: {image: x, workingDir: /app, watch: [src]}}}`, "a")
	if err, _ := r.wait(3 * time.Second); err != nil && strings.Contains(err.Error(), "failed to stat") {
		t.Fatal(err)
	}
}

func TestSharedHookRace(t *testing.T) { // for -race
	r := start(t, `
tasks:
  hook: {command: [echo, a, b], args: [c]}
  a: {sh: "true", lifecycle: {onSuccess: hook}}
  b: {sh: "true", lifecycle: {onSuccess: hook}}
  c: {sh: "true", lifecycle: {onSuccess: hook}}`, "a", "b", "c")
	r.wait(5 * time.Second)
}

// ---- probes in virtual time, with a fake transport ----

type rt func(*http.Request) (*http.Response, error)

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeHTTP(t *testing.T, f rt) {
	old := http.DefaultTransport
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = old })
}

var okResp = func() *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}
}

func httpProbe() types.Probe {
	return types.Probe{HTTPGet: &types.HTTPGetAction{Port: 80}, PeriodSeconds: 1, FailureThreshold: 3}
}

func TestProbeBlip(t *testing.T) {
	n := 0
	fakeHTTP(t, func(*http.Request) (*http.Response, error) {
		if n++; n == 3 {
			return nil, errors.New("blip")
		}
		return okResp(), nil
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		ready, mu := 0, sync.Mutex{}
		go probeLoop(ctx, httpProbe(), func(ok bool, _ error) { mu.Lock(); ready++; mu.Unlock() })
		time.Sleep(6500 * time.Millisecond)
		cancel()
		time.Sleep(time.Minute)
		mu.Lock()
		defer mu.Unlock()
		if ready != 1 {
			t.Errorf("ready callback ran %d times for one failure below the threshold of 3", ready)
		}
	})
}

func TestProbeHang(t *testing.T) {
	fakeHTTP(t, func(r *http.Request) (*http.Response, error) {
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(24 * time.Hour): // server accepts, never replies
			return nil, errors.New("test end")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		failed := false
		go probeLoop(ctx, httpProbe(), func(ok bool, _ error) { failed = !ok })
		time.Sleep(time.Hour)
		if !failed {
			t.Error("no failure reported after 1h of a server that does not reply")
		}
		cancel()
		time.Sleep(48 * time.Hour) // let the goroutine leave the bubble
	})
}

func TestProbeCallbackAfterCancel(t *testing.T) {
	fakeHTTP(t, func(*http.Request) (*http.Response, error) { time.Sleep(2 * time.Second); return okResp(), nil })
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		go probeLoop(ctx, httpProbe(), func(ok bool, _ error) {
			if ctx.Err() != nil {
				t.Errorf("callback(%v) after the run was cancelled", ok)
			}
		})
		time.Sleep(2 * time.Second) // probe in flight from 1s to 3s
		cancel()
		time.Sleep(5 * time.Second)
	})
}

func TestReadinessBlipRestartsChildren(t *testing.T) {
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if n++; n == 2 {
			w.WriteHeader(503)
		}
	}))
	defer srv.Close()
	port := strings.Split(srv.URL, ":")[2]
	r := start(t, `
tasks:
  a: {sh: "sleep 30", ports: "`+port+`", readinessProbe: "http://localhost:`+port+`/?period=1s&failureThreshold=20"}
  b: {type: Service, sh: "echo b-start >> trace; sleep 30", dependencies: [a]}`, "b")
	time.Sleep(4500 * time.Millisecond)
	c := strings.Count(trace(), "b-start")
	r.stop()
	if c != 1 {
		r.dump()
		t.Fatalf("one 503 of a threshold of 20 restarted b: %d starts", c)
	}
}

func TestEventsMoreThan100Tasks(t *testing.T) {
	d := NewDAG[*TaskNode]("x")
	for i := range 101 {
		d.AddNode(fmt.Sprint(i), &TaskNode{Name: fmt.Sprint(i)})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go StartServer(ctx, 38417, &sync.WaitGroup{}, d, make(chan *TaskNode))
	time.Sleep(300 * time.Millisecond)
	c := http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get("http://localhost:38417/events")
	if err != nil {
		t.Fatalf("no events for 101 tasks: %v", err)
	}
	resp.Body.Close()
}

func openFDs() int { d, _ := os.ReadDir("/proc/self/fd"); return len(d) }

func TestTCPProbeLeaksConnections(t *testing.T) {
	srv := httptest.NewServer(nil)
	defer srv.Close()
	var port uint16
	fmt.Sscan(strings.Split(srv.URL, ":")[2], &port)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	before := openFDs()
	// a negative period makes time.Sleep return at once: many periods in a short time
	go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: port}, PeriodSeconds: -1}, func(bool, error) {})
	time.Sleep(20 * time.Millisecond)
	cancel()
	time.Sleep(50 * time.Millisecond)
	if n := openFDs(); n > before+10 {
		t.Errorf("open fds %d -> %d after the probe loop ended", before, n)
	}
}

func TestEmptyProbePanics(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v (in production: in a goroutine, so kit crashes)", r)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	probeLoop(ctx, types.Probe{PeriodSeconds: 1}, func(bool, error) {})
}
