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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kitproj/kit/internal/types"
	"sigs.k8s.io/yaml"
)

// Each TestAudit* asserts the EXPECTED behaviour; a failure is a reproduction.

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// auditRun runs the workflow; after d it cancels the context (like Ctrl-C).
// selfExit tells if RunSubgraph returned before d.
func auditRun(t *testing.T, y string, d time.Duration, names, skip []string) (err error, selfExit bool, out string) {
	t.Helper()
	wf := &types.Workflow{}
	if e := yaml.Unmarshal([]byte(y), wf); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	buf := &syncBuf{}
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(buf, "", log.Lmicroseconds), wf, names, skip)
	}()
	select {
	case err = <-done:
		selfExit = true
	case <-time.After(d):
		cancel()
		select {
		case err = <-done:
		case <-time.After(15 * time.Second):
			t.Fatalf("RunSubgraph did not return 15s after cancel\n%s", buf)
		}
	}
	out = buf.String()
	t.Logf("err=%v selfExit=%v\n%s", err, selfExit, out)
	return
}

func lines(f string) int { b, _ := os.ReadFile(f); return strings.Count(string(b), "\n") }

func TestAuditControl(t *testing.T) {
	t.Chdir(t.TempDir())
	err, self, _ := auditRun(t, `tasks: {a: {sh: "echo a>>o"}, b: {sh: "echo b>>o", dependencies: a}}`, 5*time.Second, []string{"b"}, nil)
	if err != nil || !self || lines("o") != 2 {
		t.Fatal(err, self, lines("o"))
	}
}

func TestAuditDevNullLog(t *testing.T) {
	t.Chdir(t.TempDir())
	if err, _, _ := auditRun(t, `tasks: {a: {sh: "echo hi", log: /dev/null}}`, 5*time.Second, []string{"a"}, nil); err != nil {
		t.Errorf("log: /dev/null made a successful job fail: %v", err)
	}
}

func TestAuditLastLineLost(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, _, out := auditRun(t, `tasks: {a: {sh: "printf no-newline"}}`, 5*time.Second, []string{"a"}, nil); !strings.Contains(out, "no-newline") {
		t.Error("unterminated last line never reached the console")
	}
}

func TestAuditChildRunsTwice(t *testing.T) {
	t.Chdir(t.TempDir())
	auditRun(t, `
tasks:
  a: {sh: "sleep 0.5"}
  b: {sh: "true", lifecycle: {onSuccess: h}}
  h: {sh: "sleep 1.5"}
  c: {sh: "echo c>>o; sleep 3", dependencies: [a, b]}
`, 9*time.Second, []string{"c"}, nil)
	if n := lines("o"); n != 1 {
		t.Errorf("child ran %d times, want 1", n)
	}
}

func probeServer(t *testing.T, h http.HandlerFunc) int {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.Listener.Addr().(*net.TCPAddr).Port
}

func TestAuditReadinessBlipRestartsChildren(t *testing.T) {
	t.Chdir(t.TempDir())
	var n atomic.Int32
	port := probeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 3 {
			w.WriteHeader(500)
		}
	})
	auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "sleep 60", readinessProbe: "http://localhost:%d/?period=1s&initialDelay=1s&failureThreshold=20"}
  c: {sh: "echo c>>o; sleep 60", dependencies: s}
`, port), 7*time.Second, []string{"c"}, nil)
	if n := lines("o"); n != 1 {
		t.Errorf("child started %d times after one failed probe of 20 allowed, want 1", n)
	}
}

func TestAuditLivenessRestarts(t *testing.T) {
	t.Chdir(t.TempDir())
	port := probeServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "echo s>>o; sleep 60", livenessProbe: "http://localhost:%d/?period=1s&initialDelay=1s&failureThreshold=1"}
`, port), 8*time.Second, []string{"s"}, nil)
	if n := lines("o"); n < 2 {
		t.Errorf("service started %d time(s), want a restart after the liveness failure", n)
	}
}

func TestAuditProbeFailureNeverReported(t *testing.T) {
	t.Chdir(t.TempDir())
	port := probeServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) })
	err, self, _ := auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "sleep 60", ports: 1, restartPolicy: Never, readinessProbe: "http://localhost:%d/?period=1s&initialDelay=1s&failureThreshold=1"}
`, port), 6*time.Second, []string{"s"}, nil)
	if err == nil {
		t.Errorf("readiness failure with restartPolicy Never: err=nil (selfExit=%v), want failed tasks", self)
	}
}

func TestAuditSemaphoreShutdown(t *testing.T) {
	t.Chdir(t.TempDir())
	err, _, _ := auditRun(t, `
semaphores: {x: 1}
tasks:
  a: {sh: "sleep 60", semaphore: x}
  b: {sh: "sleep 60", semaphore: x}
`, time.Second, []string{"a", "b"}, nil)
	if err != nil {
		t.Errorf("plain shutdown reported a failure: %v", err)
	}
}

func TestAuditProbeBeforeSemaphore(t *testing.T) {
	t.Chdir(t.TempDir())
	l, _ := net.Listen("tcp", "localhost:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	auditRun(t, fmt.Sprintf(`
semaphores: {x: 1}
tasks:
  a: {sh: "sleep 4", semaphore: x}
  s: {sh: "echo s>>o; sleep 60", semaphore: x, dependencies: g, readinessProbe: "tcp://localhost:%d?period=1s&initialDelay=1s&failureThreshold=2"}
  g: {sh: "sleep 0.3"}
`, port), 9*time.Second, []string{"a", "s"}, nil)
	if lines("o") == 0 {
		t.Error("service was failed by its probe while queued for the semaphore, and never started")
	}
}

func TestAuditStalledStartingUnblocks(t *testing.T) {
	t.Chdir(t.TempDir())
	l, _ := net.Listen("tcp", "localhost:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	_, _, out := auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "sleep 60", ports: %d, stalledTimeout: 300ms}
  j: {sh: "sleep 1"}
  c: {sh: "echo c>>o", dependencies: [s, j]}
`, port), 3*time.Second, []string{"c"}, nil)
	if lines("o") != 0 {
		t.Error("child ran although the service never became ready")
	}
	_ = out
}

func TestAuditServiceNeverKilledWhenReady(t *testing.T) {
	t.Chdir(t.TempDir())
	_, self, _ := auditRun(t, `tasks: {s: {type: Service, restartPolicy: Never, sh: "sleep 2; echo done>>o"}}`, 5*time.Second, []string{"s"}, nil)
	if lines("o") == 0 {
		t.Errorf("service killed as soon as it was running (selfExit=%v)", self)
	}
}

func TestAuditSkippedServiceHangs(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, self, _ := auditRun(t, `tasks: {s: {type: Service, sh: "sleep 60"}, j: {sh: "true"}}`, 3*time.Second, []string{"s", "j"}, []string{"s"}); !self {
		t.Error("all requested tasks succeeded/skipped, but kit did not exit")
	}
}

func TestAuditAlwaysJobChildDelay(t *testing.T) {
	t.Chdir(t.TempDir())
	auditRun(t, `
tasks:
  a: {sh: "true", restartPolicy: Always}
  c: {sh: "echo c>>o; sleep 60", dependencies: a}
`, 2*time.Second, []string{"c"}, nil)
	if lines("o") == 0 {
		t.Error("child not started 2s after its parent succeeded")
	}
}

func TestAuditHostPortPrinted(t *testing.T) {
	t.Chdir(t.TempDir())
	port := probeServer(t, func(w http.ResponseWriter, r *http.Request) {})
	_, _, out := auditRun(t, fmt.Sprintf(`tasks: {s: {sh: "sleep 60", ports: %d, readinessProbe: "tcp://localhost:%d?period=1s&initialDelay=1s"}}`, port, port), 2500*time.Millisecond, []string{"s"}, nil)
	if strings.Contains(out, "http://localhost:0") {
		t.Error("printed http://localhost:0")
	}
}

func TestAuditWatchedDirTargets(t *testing.T) {
	t.Chdir(t.TempDir())
	os.MkdirAll("src", 0o755)
	os.WriteFile("src/a", []byte("1"), 0o644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes("src/a", old, old)
	os.Chtimes("src", old, old)
	os.WriteFile("out", nil, 0o644)
	mid := time.Now().Add(-30 * time.Minute)
	os.Chtimes("out", mid, mid)
	go func() { time.Sleep(time.Second); os.WriteFile("src/a", []byte("2"), 0o644) }()
	auditRun(t, `tasks: {b: {sh: "echo b>>o", watch: src, targets: out}, s: {type: Service, sh: "sleep 60"}}`, 3*time.Second, []string{"b", "s"}, nil)
	if lines("o") == 0 {
		t.Error("source in watched dir is newer than the target, but the task was skipped")
	}
}

func TestAuditAtomicSaveWatch(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("f", []byte("1"), 0o644)
	go func() {
		for i := 0; i < 2; i++ {
			time.Sleep(time.Second)
			os.WriteFile("f.tmp", []byte("2"), 0o644)
			os.Rename("f.tmp", "f")
		}
	}()
	auditRun(t, `tasks: {b: {sh: "echo b>>o", watch: f}, s: {type: Service, sh: "sleep 60"}}`, 4*time.Second, []string{"b", "s"}, nil)
	if n := lines("o"); n < 2 {
		t.Errorf("task ran %d time(s) after rename-over saves of the watched file", n)
	}
}

func TestAuditEmptyProbePanics(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("probe goroutine panics (kills kit): %v", r)
		}
	}()
	wf := &types.Workflow{}
	if err := yaml.Unmarshal([]byte(`tasks: {s: {sh: "sleep 60", readinessProbe: {periodSeconds: 1}}}`), wf); err != nil {
		return
	}
	task := wf.Tasks["s"]
	if task.Validate() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	probeLoop(ctx, *task.GetReadinessProbe(), func(bool, error) {})
}

func TestAuditProbeCallbackAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	port := probeServer(t, func(w http.ResponseWriter, r *http.Request) {
		cancel()
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(500)
	})
	probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: uint16(port)}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1},
		func(ok bool, err error) { t.Errorf("callback(%v, %v) after ctx was cancelled", ok, err) })
}

func TestAuditProbeSleepIgnoresCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		start := time.Now()
		go func() { time.Sleep(time.Second); cancel() }()
		probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: 1}, InitialDelaySeconds: 3600}, func(bool, error) {})
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("probeLoop returned %v after start, ctx was cancelled at 1s", d)
		}
	})
}

func TestAuditTCPProbeLeaksConns(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	var closed, accepted atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go func() { io.Copy(io.Discard, c); closed.Add(1) }()
		}
	}()
	fds := func() int { e, _ := os.ReadDir("/proc/self/fd"); return len(e) }
	before := fds()
	ctx, cancel := context.WithTimeout(context.Background(), 4500*time.Millisecond)
	defer cancel()
	probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, InitialDelaySeconds: 1, PeriodSeconds: 1}, func(bool, error) {})
	if closed.Load() != accepted.Load() {
		t.Errorf("accepted %d probe connections, %d closed; fds %d -> %d", accepted.Load(), closed.Load(), before, fds())
	}
}

func startUI(t *testing.T, nodes map[string]*TaskNode) string {
	l, _ := net.Listen("tcp", "localhost:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	d := NewDAG[*TaskNode]("x")
	d.Nodes = nodes
	go StartServer(ctx, port, &sync.WaitGroup{}, d, make(chan *TaskNode))
	time.Sleep(300 * time.Millisecond)
	return fmt.Sprintf("http://localhost:%d", port)
}

func stream(t *testing.T, url string, d time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "ERR " + err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

func TestAuditEventsOver100Tasks(t *testing.T) {
	for _, n := range []int{100, 101} {
		nodes := map[string]*TaskNode{}
		for i := 0; i < n; i++ {
			nodes[fmt.Sprint(i)] = &TaskNode{Name: fmt.Sprint(i)}
		}
		if got := strings.Count(stream(t, startUI(t, nodes)+"/events", 2*time.Second), "data:"); got != n {
			t.Errorf("%d tasks: /events delivered %d", n, got)
		}
	}
}

func TestAuditLogTail(t *testing.T) {
	dir := t.TempDir()
	mk := func(name, s string) string { p := dir + "/" + name; os.WriteFile(p, []byte(s), 0o644); return p }
	add := func(p, s string) { f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0); f.WriteString(s); f.Close() }
	long := mk("long", strings.Repeat("x", 70000)+"\nafter\n")
	part := mk("part", "hel")
	trunc := mk("trunc", "old old old old\n")
	url := startUI(t, map[string]*TaskNode{"long": {logFile: long}, "part": {logFile: part}, "trunc": {logFile: trunc}})
	if s := stream(t, url+"/logs/long", 1500*time.Millisecond); !strings.Contains(s, "after") {
		t.Errorf("70000-byte line ends the log stream: %.80q", s)
	}
	go func() { time.Sleep(500 * time.Millisecond); add(part, "lo\n") }()
	if s := stream(t, url+"/logs/part", 2500*time.Millisecond); !strings.Contains(s, "hello") {
		t.Errorf("partial line split: %q", s)
	}
	go func() {
		time.Sleep(500 * time.Millisecond)
		f, _ := os.Create(trunc)
		f.WriteString("new\n")
		f.Close()
	}()
	if s := stream(t, url+"/logs/trunc", 3500*time.Millisecond); !strings.Contains(s, "new") {
		t.Errorf("output of the re-run (log truncated by os.Create) never streamed: %q", s)
	}
}

func TestAuditUIPortInUsePanics(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("StartServer panics (kills kit, in a goroutine): %v", r)
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	StartServer(ctx, l.Addr().(*net.TCPAddr).Port, &sync.WaitGroup{}, NewDAG[*TaskNode]("x"), make(chan *TaskNode))
}
