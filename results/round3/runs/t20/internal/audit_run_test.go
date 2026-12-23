package internal

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type result struct {
	out     *syncBuf
	cancel  context.CancelFunc
	done    chan error
	elapsed time.Duration
}

func start(t *testing.T, wf *types.Workflow, names ...string) *result {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &result{out: &syncBuf{}, cancel: cancel, done: make(chan error, 1)}
	go func() { r.done <- RunSubgraph(ctx, cancel, 0, false, log.New(r.out, "", log.Lmicroseconds), wf, names, nil) }()
	t.Cleanup(func() {
		cancel()
		if t.Failed() {
			t.Log("\n" + r.out.String())
		}
	})
	return r
}

// wait returns (err, true) if the run ended in d.
func (r *result) wait(d time.Duration) (error, bool) {
	select {
	case err := <-r.done:
		return err, true
	case <-time.After(d):
		return nil, false
	}
}

func parse(t *testing.T, s string) *types.Workflow {
	t.Helper()
	wf := &types.Workflow{}
	if err := yaml.Unmarshal([]byte(s), wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

func lines(path string) int {
	b, _ := os.ReadFile(path)
	return strings.Count(string(b), "\n")
}

func eventually(t *testing.T, d time.Duration, what string, f func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !f() {
		if time.Now().After(end) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func put(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// control: harness works
func TestAuditControlDiamond(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, parse(t, `
tasks:
  a: {sh: "true"}
  b: {sh: "true", dependencies: [a]}
  c: {sh: "true", dependencies: [a]}
  d: {sh: "echo x >> d", dependencies: [b, c]}
`), "d")
	if err, ok := r.wait(10 * time.Second); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if n := lines("d"); n != 1 {
		t.Fatalf("d ran %d times", n)
	}
}

func TestAuditSharedWatchFile(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, "src", "1")
	r := start(t, parse(t, `
tasks:
  a: {sh: "echo x >> a.runs", watch: [src]}
  b: {sh: "echo x >> b.runs", watch: [src]}
  hold: {sh: "sleep 60"}
`), "a", "b", "hold")
	eventually(t, 5*time.Second, "first runs", func() bool { return lines("a.runs") == 1 && lines("b.runs") == 1 })
	time.Sleep(300 * time.Millisecond)
	put(t, "src", "2")
	time.Sleep(1500 * time.Millisecond)
	a, b := lines("a.runs"), lines("b.runs")
	r.cancel()
	if a != 2 || b != 2 {
		t.Errorf("after one change: a ran %d, b ran %d; want 2 and 2", a, b)
	}
}

func TestAuditWatchAtomicReplace(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, "src", "1")
	start(t, parse(t, `
tasks:
  a: {sh: "echo x >> a.runs", watch: [src]}
  hold: {sh: "sleep 60"}
`), "a", "hold")
	eventually(t, 5*time.Second, "first run", func() bool { return lines("a.runs") == 1 })
	time.Sleep(300 * time.Millisecond)
	put(t, "src.tmp", "2")
	if err := os.Rename("src.tmp", "src"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	n1 := lines("a.runs")
	put(t, "src", "3") // an ordinary write, afterwards
	time.Sleep(time.Second)
	if n2 := lines("a.runs"); n1 != 2 || n2 != 3 {
		t.Errorf("runs after rename = %d (want 2), after later write = %d (want 3)", n1, n2)
	}
}

func TestAuditSemaphoreCancelOnShutdown(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := parse(t, `
semaphores: {s: 1}
tasks:
  a: {sh: "sleep 60", semaphore: s}
  b: {sh: "sleep 60", semaphore: s}
lifecycle: {onFailure: hook}
`)
	wf.Tasks["hook"] = types.Task{Sh: "touch hook.ran"}
	r := start(t, wf, "a", "b")
	eventually(t, 5*time.Second, "both", func() bool {
		return strings.Contains(r.out.String(), "job running") && strings.Count(r.out.String(), "waiting for semaphore") == 2
	})
	r.cancel()
	err, ok := r.wait(10 * time.Second)
	_, hookErr := os.Stat("hook.ran")
	if !ok || err != nil || hookErr == nil {
		t.Errorf("interrupt: ended=%v err=%v, onFailure hook ran=%v; want nil error and no hook", ok, err, hookErr == nil)
	}
}

func TestAuditSemaphoreCancelOnRerun(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, "src", "1")
	r := start(t, parse(t, `
semaphores: {s: 1}
tasks:
  a: {sh: "sleep 4", semaphore: s}
  b: {sh: "sleep 4", semaphore: s, watch: [src]}
  c: {sh: "sleep 4", semaphore: s, watch: [src2]}
`+""), "a")
	r.cancel()
	r.wait(5 * time.Second)
	// b depends on a "started" marker so that a holds the only seat
	put(t, "src2", "1")
	r = start(t, parse(t, `
semaphores: {s: 1}
tasks:
  gate: {sh: "while [ ! -e a.started ]; do sleep 0.05; done"}
  a: {sh: "touch a.started; sleep 4", semaphore: s}
  b: {sh: "true", semaphore: s, watch: [src], dependencies: [gate]}
`), "a", "b")
	eventually(t, 5*time.Second, "b waits", func() bool { return strings.Contains(r.out.String(), "[b] (waiting)  waiting for semaphore") })
	time.Sleep(200 * time.Millisecond)
	put(t, "src", "2")
	if err, ok := r.wait(15 * time.Second); !ok || err != nil {
		t.Errorf("editing a watched file while b waits: ended=%v err=%v; want both to succeed", ok, err)
	}
}

func TestAuditLivenessFailureRestarts(t *testing.T) {
	t.Chdir(t.TempDir())
	var mu sync.Mutex
	ok := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !ok {
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	for _, kind := range []string{"livenessProbe", "readinessProbe"} {
		for _, policy := range []string{"Always", "Never"} {
			t.Run(kind+policy, func(t *testing.T) {
				os.Remove("runs")
				mu.Lock()
				ok = true
				mu.Unlock()
				wf := parse(t, fmt.Sprintf(`
tasks:
  s:
    type: Service
    restartPolicy: %s
    sh: "echo x >> runs; exec sleep 60"
    %s: {httpGet: {port: %d, path: /}, initialDelaySeconds: 1, periodSeconds: 1, failureThreshold: 1}
  hold: {sh: "sleep 60"}
`, policy, kind, port))
				r := start(t, wf, "s", "hold")
				time.Sleep(1500 * time.Millisecond)
				mu.Lock()
				ok = false
				mu.Unlock()
				eventually(t, 5*time.Second, "probe fails", func() bool { return strings.Contains(r.out.String(), "probe failed") })
				if policy == "Always" {
					mu.Lock()
					ok = true
					mu.Unlock()
					time.Sleep(6 * time.Second)
					if n := lines("runs"); n < 2 {
						t.Errorf("service ran %d time(s) 6s after the probe failed; want a restart", n)
					}
				} else {
					err, ended := r.wait(5 * time.Second)
					if !ended || err == nil {
						t.Errorf("ended=%v err=%v; want exit with a failure", ended, err)
					}
				}
			})
		}
	}
}

func TestAuditProbeCancelsPendingRestart(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := buildListener(t); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	r := start(t, parse(t, fmt.Sprintf(`
tasks:
  s:
    command: [%q, "-test.run=TestAuditHelperListener"]
    env: {AUDIT_LISTEN: "%d"}
    ports: "%d"
    readinessProbe: {tcpSocket: {port: %d}, periodSeconds: 1, failureThreshold: 1}
`, os.Args[0], port, port, port)), "s")
	eventually(t, 20*time.Second, "crash", func() bool { return strings.Contains(r.out.String(), "exit status 3") })
	time.Sleep(7 * time.Second)
	if n := lines("runs"); n < 2 {
		t.Errorf("crashed Always service ran %d time(s) after 7s, want >= 2", n)
	}
}

func buildListener(*testing.T) error { return nil }

// helper process: listens for 2.5s and then crashes
func TestAuditHelperListener(t *testing.T) {
	p := os.Getenv("AUDIT_LISTEN")
	if p == "" {
		t.Skip()
	}
	f, _ := os.OpenFile("runs", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	fmt.Fprintln(f, "x")
	f.Close()
	l, err := net.Listen("tcp", "localhost:"+p)
	if err != nil {
		os.Exit(4)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	time.Sleep(2500 * time.Millisecond)
	os.Exit(3)
}

func TestAuditLateProbeOverwritesFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { time.Sleep(2 * time.Second) }))
	defer srv.Close()
	r := start(t, parse(t, fmt.Sprintf(`
tasks:
  s:
    type: Service
    restartPolicy: OnFailure
    sh: "sleep 1.5; exit 1"
    readinessProbe: {httpGet: {port: %d, path: /}, initialDelaySeconds: 1, periodSeconds: 1}
  child: {sh: "touch child.ran", dependencies: [s]}
`, srv.Listener.Addr().(*net.TCPAddr).Port)), "child")
	eventually(t, 5*time.Second, "failed", func() bool { return strings.Contains(r.out.String(), "exit status 1") })
	time.Sleep(2 * time.Second)
	if _, err := os.Stat("child.ran"); err == nil {
		t.Errorf("child ran although the only run of the service had already failed")
	}
}

// C fails with OnFailure while its service parent is down. The restart event
// is dropped as blocked and the parent's recovery is judged not fresh.
func TestAuditLostRestartWhileServiceDown(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, parse(t, `
tasks:
  s:
    type: Service
    sh: 'echo x >> s.runs; if [ $(wc -l < s.runs) = 1 ]; then sleep 2; exit 1; fi; exec sleep 60'
  c:
    dependencies: [s]
    restartPolicy: OnFailure
    sh: 'echo x >> c.runs; if [ $(wc -l < c.runs) = 1 ]; then sleep 0.5; exit 1; fi'
`), "c")
	// s: down from t=2 to t=5. c: fails at t=0.5, wants to restart at t=3.5
	err, ended := r.wait(12 * time.Second)
	if !ended || err != nil || lines("c.runs") != 2 {
		t.Errorf("ended=%v err=%v s ran %d c ran %d; want c to run again after s recovered", ended, err, lines("s.runs"), lines("c.runs"))
	}
}

func TestAuditServiceNeverKilledWhenReady(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, parse(t, `
tasks:
  s: {type: Service, restartPolicy: Never, sh: "sleep 2; touch finished"}
`), "s")
	r.wait(6 * time.Second)
	if _, err := os.Stat("finished"); err != nil {
		t.Errorf("kit stopped the running service: %v", err)
	}
}

func TestAuditAlwaysJobQueuesChildren(t *testing.T) {
	t.Chdir(t.TempDir())
	start(t, parse(t, `
tasks:
  a: {sh: "sleep 0.1", restartPolicy: Always}
  c: {sh: "echo x >> c.runs", dependencies: [a]}
  hold: {sh: "sleep 60"}
`), "c", "hold")
	time.Sleep(2500 * time.Millisecond)
	n1 := lines("c.runs")
	time.Sleep(11 * time.Second)
	t.Logf("c runs at 2.5s: %d, at 13.5s: %d", n1, lines("c.runs"))
	if n1 != 1 {
		t.Errorf("c not started 2.4s after its parent succeeded")
	}
}

func TestAuditUnterminatedLastLine(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, parse(t, `tasks: {a: {sh: "printf LAST"}}`), "a")
	r.wait(5 * time.Second)
	b, _ := os.ReadFile("logs/a.log")
	if !strings.Contains(r.out.String(), "LAST") {
		t.Errorf("console output has no LAST; log file has %q", b)
	}
}

func TestAuditStallAfterMutexWait(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := parse(t, `
tasks:
  gate: {sh: "while [ ! -e a.started ]; do sleep 0.05; done"}
  a: {sh: "touch a.started; sleep 2.5", mutex: audit-stall}
  b: {sh: "sleep 5", mutex: audit-stall, dependencies: [gate]}
`)
	b := wf.Tasks["b"]
	b.StalledTimeout = &metav1.Duration{Duration: time.Second}
	wf.Tasks["b"] = b
	r := start(t, wf, "a", "b")
	r.wait(20 * time.Second)
	if !strings.Contains(r.out.String(), "no output for 1s") {
		t.Errorf("b was silent for 5s with stalledTimeout=1s and was not marked stalled")
	}
}

func TestAuditHostPortMessage(t *testing.T) {
	t.Chdir(t.TempDir())
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	r := start(t, parse(t, fmt.Sprintf(`
tasks:
  s:
    sh: "sleep 60"
    ports: %d
    readinessProbe: "tcp://localhost:%d?initialDelay=1s"
`, port, port)), "s")
	eventually(t, 5*time.Second, "running", func() bool { return strings.Contains(r.out.String(), "- s: http") })
	if !strings.Contains(r.out.String(), "http://localhost:"+strconv.Itoa(port)) {
		t.Errorf("wrong URL printed")
	}
}

func TestAuditLowercaseType(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, parse(t, `tasks: {s: {type: service, sh: "exit 0"}}`), "s")
	if err, ended := r.wait(2 * time.Second); ended {
		t.Errorf("type: service was accepted but ran as a job (exit after first run, err=%v)", err)
	}
}

func TestAuditSkipWatchedDir(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "src"), 0755)
	put(t, filepath.Join(d, "src", "a"), "1")
	put(t, filepath.Join(d, "out"), "1")
	now := time.Now()
	os.Chtimes(filepath.Join(d, "src"), now, now.Add(-time.Hour))
	os.Chtimes(filepath.Join(d, "out"), now, now.Add(-time.Minute))
	os.Chtimes(filepath.Join(d, "src", "a"), now, now)
	task := types.Task{WorkingDir: d, Watch: types.Strings{"src"}, Targets: types.Strings{"out"}}
	if task.Skip() {
		t.Errorf("Skip()=true, but src/a is newer than the target")
	}
}

// fake clock, real loopback dials
func TestAuditProbeLeaksConnections(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	var mu sync.Mutex
	open := 0
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			open++
			mu.Unlock()
			go func() { io.Copy(io.Discard, c); mu.Lock(); open--; mu.Unlock() }()
		}
	}()
	before, _ := os.ReadDir("/proc/self/fd")
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, PeriodSeconds: 1}, func(bool, error) {})
		time.Sleep(50*time.Second + 500*time.Millisecond)
		cancel()
		time.Sleep(2 * time.Second)
	})
	time.Sleep(200 * time.Millisecond)
	after, _ := os.ReadDir("/proc/self/fd")
	mu.Lock()
	defer mu.Unlock()
	if open > 0 {
		t.Errorf("50 probes: %d connections still open, fds %d -> %d", open, len(before), len(after))
	}
}

func serve(t *testing.T, dag DAG[*TaskNode]) (string, context.CancelFunc) {
	port := freePort(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go StartServer(ctx, port, &sync.WaitGroup{}, dag, make(chan *TaskNode))
	u := fmt.Sprintf("http://localhost:%d", port)
	eventually(t, 5*time.Second, "server", func() bool {
		r, err := http.Get(u + "/dag")
		if err == nil {
			r.Body.Close()
		}
		return err == nil
	})
	return u, cancel
}

func TestAuditEventsOver100Tasks(t *testing.T) {
	for _, n := range []int{100, 101} {
		dag := NewDAG[*TaskNode]("x")
		for i := range n {
			name := fmt.Sprint(i)
			dag.AddNode(name, &TaskNode{Name: name, Phase: "pending", mu: &sync.Mutex{}})
		}
		u, _ := serve(t, dag)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		req, _ := http.NewRequestWithContext(ctx, "GET", u+"/events", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Errorf("%d tasks: no response: %v", n, err)
		} else {
			resp.Body.Close()
		}
		cancel()
	}
}

func TestAuditLogTailAfterTruncate(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, "l", "first run output\n")
	dag := NewDAG[*TaskNode]("x")
	dag.AddNode("a", &TaskNode{Name: "a", logFile: "l", mu: &sync.Mutex{}})
	u, _ := serve(t, dag)
	resp, err := http.Get(u + "/logs/a")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got := &syncBuf{}
	go io.Copy(got, resp.Body)
	eventually(t, 3*time.Second, "first", func() bool { return strings.Contains(got.String(), "first run") })
	put(t, "l", "second\n") // os.Create + write, as a new run does
	time.Sleep(2500 * time.Millisecond)
	if !strings.Contains(got.String(), "second") {
		t.Errorf("tail did not deliver the new run's output, got %q", got.String())
	}
}
