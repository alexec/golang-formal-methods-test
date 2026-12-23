package internal

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kitproj/kit/internal/types"
	"sigs.k8s.io/yaml"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type result struct {
	err     error
	timeout bool // still running when the time limit cancelled it
	log     string
}

func auditRun(t *testing.T, y string, names []string, skip []string, limit time.Duration, during func()) result {
	t.Helper()
	t.Chdir(t.TempDir())
	return auditRunHere(t, y, names, skip, limit, during)
}

func auditRunHere(t *testing.T, y string, names []string, skip []string, limit time.Duration, during func()) result {
	t.Helper()
	wf := &types.Workflow{}
	if err := yaml.Unmarshal([]byte(y), wf); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	buf := &syncBuf{}
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(buf, "", log.Lmicroseconds), wf, names, skip)
	}()
	if during != nil {
		go during()
	}
	r := result{}
	select {
	case r.err = <-done:
	case <-time.After(limit):
		r.timeout = true
		cancel()
		select {
		case r.err = <-done:
		case <-time.After(15 * time.Second):
			t.Errorf("RunSubgraph did not return 15s after cancel")
		}
	}
	r.log = buf.String()
	return r
}

func lines(f string) int {
	b, _ := os.ReadFile(f)
	return bytes.Count(b, []byte("\n"))
}

func freePort() int {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func port(s *httptest.Server) int { return s.Listener.Addr().(*net.TCPAddr).Port }

// control: a plain graph works
func TestAuditControl(t *testing.T) {
	r := auditRun(t, `tasks: {a: {sh: echo x >> a}, b: {sh: echo x >> b, dependencies: a}}`, []string{"b"}, nil, 10*time.Second, nil)
	if r.err != nil || r.timeout || lines("a") != 1 || lines("b") != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestAuditLogDevNull(t *testing.T) {
	r := auditRun(t, `tasks: {a: {sh: "echo hello", log: /dev/null}}`, []string{"a"}, nil, 10*time.Second, nil)
	if r.err != nil {
		t.Errorf("err=%v\n%s", r.err, r.log)
	}
}

func TestAuditDiamondHookRunsTwice(t *testing.T) {
	r := auditRun(t, `
tasks:
  a: {sh: "true", lifecycle: {onSuccess: hook}}
  hook: {sh: "sleep 1.5"}
  b: {sh: "sleep 0.5"}
  c: {sh: "echo start >> c; sleep 3; echo end >> cend", dependencies: [a, b]}
`, []string{"c"}, nil, 15*time.Second, nil)
	if n := lines("c"); n != 1 {
		t.Errorf("c started %d times, want 1; err=%v\n%s", n, r.err, r.log)
	}
}

func TestAuditAlwaysJobChildren(t *testing.T) {
	r := auditRun(t, `
tasks:
  a: {sh: "echo x >> a; sleep 0.3", restartPolicy: Always}
  b: {sh: "echo x >> b", dependencies: a}
`, []string{"b"}, nil, 12*time.Second, nil)
	first := strings.Index(r.log, "queuing")
	restart := strings.Index(r.log, "restarting")
	t.Logf("timeout=%v a=%d b=%d", r.timeout, lines("a"), lines("b"))
	if first > restart || lines("b") == 0 {
		t.Errorf("child queued only after the restart delay; b ran %d times\n%s", lines("b"), r.log)
	}
}

func TestAuditSemaphoreCancelIsFailure(t *testing.T) {
	r := auditRun(t, `
semaphores: {s: 1}
tasks:
  a: {sh: "sleep 5", semaphore: s}
  b: {sh: "sleep 5", semaphore: s}
`, []string{"a", "b"}, nil, time.Second, nil)
	if r.err != nil {
		t.Errorf("interrupt while waiting for a semaphore: err=%v\n%s", r.err, r.log)
	}
}

func TestAuditSemaphoreWatchRerunKillsGraph(t *testing.T) {
	t.Chdir(t.TempDir())
	_ = os.WriteFile("src", nil, 0644)
	r := auditRunHere(t, `
semaphores: {s: 1}
tasks:
  hold: {sh: "sleep 3", semaphore: s}
  b: {sh: "echo x >> b", semaphore: s, watch: src, dependencies: d}
  d: {sh: "sleep 0.5"}
`, []string{"hold", "b"}, nil, 15*time.Second, func() {
		time.Sleep(1200 * time.Millisecond)
		_ = os.WriteFile("src", []byte("x"), 0644)
	})
	if r.err != nil || lines("b") != 1 {
		t.Errorf("err=%v b=%d\n%s", r.err, lines("b"), r.log)
	}
}

func TestAuditLivenessNotRestarted(t *testing.T) {
	r := auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "echo x >> s; exec sleep 60", type: Service, livenessProbe: {tcpSocket: {port: %d}, periodSeconds: 1, failureThreshold: 1}}
`, freePort()), []string{"s"}, nil, 10*time.Second, nil)
	if n := lines("s"); n < 2 {
		t.Errorf("service started %d time(s) in 10s, liveness failed after 1s; err=%v\n%s", n, r.err, r.log)
	}
}

func TestAuditLivenessFailureLost(t *testing.T) {
	r := auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "exec sleep 60", ports: "%d", restartPolicy: Never, livenessProbe: {tcpSocket: {port: %d}, periodSeconds: 1, failureThreshold: 1}}
`, freePort(), freePort()), []string{"s"}, nil, 8*time.Second, nil)
	if r.err == nil {
		t.Errorf("liveness failed, RunSubgraph returned nil (timeout=%v)\n%s", r.timeout, r.log)
	}
}

func TestAuditProbeOutlivesTask(t *testing.T) {
	r := auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "exit 0", type: Service, restartPolicy: Never, readinessProbe: {tcpSocket: {port: %d}, periodSeconds: 1, failureThreshold: 2}}
  j: {sh: "sleep 5"}
`, freePort()), []string{"s", "j"}, nil, 12*time.Second, nil)
	if r.err != nil {
		t.Errorf("s succeeded, but: err=%v\n%s", r.err, r.log)
	}
}

func TestAuditProbeCancelsRestart(t *testing.T) {
	r := auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "echo x >> s; exit 1", type: Service, livenessProbe: {tcpSocket: {port: %d}, periodSeconds: 1, failureThreshold: 2}}
`, freePort()), []string{"s"}, nil, 10*time.Second, nil)
	if n := lines("s"); n < 2 {
		t.Errorf("crashed service started %d time(s) in 10s\n%s", n, r.log)
	}
}

func TestAuditReadinessBlipRestartsChildren(t *testing.T) {
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 3 {
			w.WriteHeader(500)
		}
	}))
	defer s.Close()
	r := auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "exec sleep 60", type: Service, readinessProbe: {httpGet: {port: %d}, periodSeconds: 1, failureThreshold: 10}}
  c: {sh: "echo x >> c; exec sleep 60", dependencies: s}
`, port(s)), []string{"c"}, nil, 7*time.Second, nil)
	if n := lines("c"); n != 1 {
		t.Errorf("one failed probe of 10 allowed; child started %d times\n%s", n, r.log)
	}
}

func TestAuditStaleProbeCallback(t *testing.T) {
	// the probe is in flight when ctx is cancelled
	in, release := make(chan struct{}), make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(in)
		<-release
	}))
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	called := make(chan bool, 1)
	go probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: uint16(port(s))}, PeriodSeconds: 1}, func(ok bool, err error) { called <- ok })
	<-in
	cancel()
	close(release)
	select {
	case ok := <-called:
		t.Errorf("callback(%v) after the run was cancelled", ok)
	case <-time.After(2 * time.Second):
	}
}

func TestAuditProbeHang(t *testing.T) {
	stop := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-stop }))
	defer s.Close()
	defer close(stop)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	called := make(chan bool, 1)
	go probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: uint16(port(s))}, PeriodSeconds: 1, FailureThreshold: 1}, func(ok bool, err error) { called <- ok })
	select {
	case <-called:
	case <-time.After(20 * time.Second):
		t.Error("server accepts but never answers: no failure after 20s (period 1s, threshold 1)")
	}
}

func TestAuditTCPProbeLeaksConn(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	var open atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			open.Add(1)
			go func() { _, _ = c.Read(make([]byte, 1)); open.Add(-1) }()
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, PeriodSeconds: 1}, func(bool, error) {})
	time.Sleep(5500 * time.Millisecond)
	if n := open.Load(); n > 1 {
		t.Errorf("%d probe connections still open", n)
	}
}

func TestAuditStalledStartingUnblocks(t *testing.T) {
	r := auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "exec sleep 60", ports: "%d", stalledTimeout: 200ms}
  j: {sh: "sleep 1"}
  c: {sh: "echo x >> c", dependencies: [s, j]}
`, freePort()), []string{"c"}, nil, 4*time.Second, nil)
	if n := lines("c"); n != 0 {
		t.Errorf("s never became ready but c ran %d time(s)\n%s", n, r.log)
	}
}

func TestAuditLowercaseService(t *testing.T) {
	r := auditRun(t, `
tasks:
  s: {sh: "exec sleep 60", type: service}
  c: {sh: "echo x >> c", dependencies: s}
`, []string{"c"}, nil, 4*time.Second, nil)
	if lines("c") != 1 {
		t.Errorf("type: service => child never ran, err=%v\n%s", r.err, r.log)
	}
}

func TestAuditLowercaseJob(t *testing.T) {
	r := auditRun(t, `
tasks:
  a: {sh: "sleep 2; echo x >> a", type: job}
  b: {sh: "sleep 0.3"}
  c: {sh: "cp a got", dependencies: [a, b]}
`, []string{"c"}, nil, 8*time.Second, nil)
	if r.err != nil {
		t.Errorf("type: job => c started before a finished: err=%v\n%s", r.err, r.log)
	}
}

func TestAuditServiceNeverIsKilled(t *testing.T) {
	for _, p := range []string{"Never", "OnFailure"} {
		r := auditRun(t, fmt.Sprintf(`tasks: {s: {sh: "exec sleep 60", type: Service, restartPolicy: %s}}`, p), []string{"s"}, nil, 4*time.Second, nil)
		if !r.timeout {
			t.Errorf("%s: kit stopped the running service, err=%v\n%s", p, r.err, r.log)
		}
	}
}

func TestAuditSkippedServiceNeverExits(t *testing.T) {
	r := auditRun(t, `tasks: {s: {sh: "exec sleep 60", type: Service}}`, []string{"s"}, []string{"s"}, 4*time.Second, nil)
	if r.timeout {
		t.Errorf("only task is skipped, kit still runs after 4s\n%s", r.log)
	}
}

func TestAuditWatchAtomicSave(t *testing.T) {
	t.Chdir(t.TempDir())
	_ = os.WriteFile("src", nil, 0644)
	r := auditRunHere(t, `tasks: {s: {sh: "echo x >> s; exec sleep 60", type: Service, watch: src}}`, []string{"s"}, nil, 4*time.Second, func() {
		time.Sleep(time.Second)
		_ = os.WriteFile("src.tmp", []byte("new"), 0644)
		_ = os.Rename("src.tmp", "src")
		time.Sleep(time.Second)
		_ = os.WriteFile("src", []byte("newer"), 0644)
	})
	if n := lines("s"); n < 2 {
		t.Errorf("src replaced, then written: service started %d time(s)\n%s", n, r.log)
	}
}

func TestAuditWatchDelete(t *testing.T) {
	t.Chdir(t.TempDir())
	_ = os.MkdirAll("src", 0755)
	_ = os.WriteFile("src/a", nil, 0644)
	auditRunHere(t, `tasks: {s: {sh: "echo x >> s; exec sleep 60", type: Service, watch: src}}`, []string{"s"}, nil, 3*time.Second, func() {
		time.Sleep(time.Second)
		_ = os.Remove("src/a")
	})
	if n := lines("s"); n < 2 {
		t.Errorf("src/a deleted: service started %d time(s)", n)
	}
}

func TestAuditWatchNestedDirs(t *testing.T) {
	t.Chdir(t.TempDir())
	_ = os.MkdirAll("src", 0755)
	var before int
	auditRunHere(t, `tasks: {s: {sh: "echo x >> s; exec sleep 60", type: Service, watch: src}}`, []string{"s"}, nil, 6*time.Second, func() {
		time.Sleep(500 * time.Millisecond)
		_ = os.MkdirAll("src/a/b/c", 0755)
		time.Sleep(2 * time.Second)
		before = lines("s")
		_ = os.WriteFile("src/a/b/c/f", []byte("x"), 0644)
	})
	if n := lines("s"); n <= before {
		t.Errorf("write to src/a/b/c/f did not re-run: before=%d after=%d", before, n)
	}
}

func TestAuditPortZeroInMessage(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	r := auditRun(t, fmt.Sprintf(`tasks: {s: {sh: "exec sleep 60", ports: %d, readinessProbe: "tcp://localhost:%d?period=1s"}}`,
		l.Addr().(*net.TCPAddr).Port, l.Addr().(*net.TCPAddr).Port), []string{"s"}, nil, 3*time.Second, nil)
	if strings.Contains(r.log, "http://localhost:0") {
		t.Errorf("%s", r.log)
	}
}

func startUI(t *testing.T, n int) (int, *TaskNode) {
	dag := NewDAG[*TaskNode]("x")
	var node *TaskNode
	for i := range n {
		node = &TaskNode{Name: fmt.Sprint(i), Phase: "pending", mu: &sync.Mutex{}, logFile: "x.log"}
		dag.AddNode(node.Name, node)
	}
	ctx, cancel := context.WithCancel(context.Background())
	wg := &sync.WaitGroup{}
	p := freePort()
	go StartServer(ctx, p, wg, dag, make(chan *TaskNode))
	time.Sleep(300 * time.Millisecond)
	t.Cleanup(cancel)
	return p, node
}

func TestAuditEventsOver100Tasks(t *testing.T) {
	for _, n := range []int{100, 101} {
		p, _ := startUI(t, n)
		c := http.Client{Timeout: 3 * time.Second}
		resp, err := c.Get(fmt.Sprintf("http://localhost:%d/events", p))
		if err != nil {
			t.Errorf("%d tasks: %v", n, err)
			continue
		}
		resp.Body.Close()
	}
}

func TestAuditLogTail(t *testing.T) {
	t.Chdir(t.TempDir())
	f, _ := os.Create("x.log")
	_, _ = f.WriteString("hel")
	p, _ := startUI(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://localhost:%d/logs/0", p), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("lo\n")
	time.Sleep(1500 * time.Millisecond)
	// what a re-run does (run.go:510-512)
	_ = os.Rename("x.log", "x.log.1")
	_ = os.WriteFile("x.log", []byte("second run\n"), 0644)
	var b bytes.Buffer
	_, _ = b.ReadFrom(resp.Body)
	if !strings.Contains(b.String(), "data: hello\n") {
		t.Errorf("line split: %q", b.String())
	}
	if !strings.Contains(b.String(), "second run") {
		t.Errorf("output of second run missing: %q", b.String())
	}
}

func TestAuditLogLongLine(t *testing.T) {
	t.Chdir(t.TempDir())
	_ = os.WriteFile("x.log", []byte(strings.Repeat("a", 70000)+"\nafter\n"), 0644)
	p, _ := startUI(t, 1)
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get(fmt.Sprintf("http://localhost:%d/logs/0", p))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	_, _ = b.ReadFrom(resp.Body)
	if !strings.Contains(b.String(), "after") {
		t.Errorf("status %d body %.80q", resp.StatusCode, b.String())
	}
}

// the child process of TestAuditPortInUse
func TestAuditPortInUseChild(t *testing.T) {
	var p int
	if _, err := fmt.Sscan(os.Getenv("AUDIT_PORT"), &p); err != nil {
		t.Skip("child only")
	}
	wf := &types.Workflow{Tasks: types.Tasks{"s": {Sh: "echo $$ > pid; exec sleep 20 >/dev/null 2>&1", Type: "Service"}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(3*time.Second, cancel)
	_ = RunSubgraph(ctx, cancel, p, false, log.New(os.Stdout, "", 0), wf, []string{"s"}, nil)
}

func TestAuditPortInUse(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	exe, _ := os.Executable()
	cmd := exec.Command(exe, "-test.run=TestAuditPortInUseChild$")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), fmt.Sprintf("AUDIT_PORT=%d", l.Addr().(*net.TCPAddr).Port))
	out, _ := cmd.CombinedOutput()
	if bytes.Contains(out, []byte("panic:")) {
		b, _ := os.ReadFile(cmd.Dir + "/pid")
		pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		t.Errorf("task process %d alive after the panic: %v\n%.600s", pid, pid > 0 && syscall.Kill(pid, 0) == nil, out)
	}
}

type rt func(*http.Request) (*http.Response, error)

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// virtual time: one failure of 20 allowed gives a second ready callback
func TestAuditProbeBlipSynctest(t *testing.T) {
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	synctest.Test(t, func(t *testing.T) {
		n := 0
		http.DefaultTransport = rt(func(r *http.Request) (*http.Response, error) {
			n++
			code := 200
			if n == 3 {
				code = 500
			}
			return &http.Response{StatusCode: code, Body: http.NoBody, Request: r}, nil
		})
		ctx, cancel := context.WithCancel(t.Context())
		var calls []string
		start := time.Now()
		go probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: 1}}, func(ok bool, err error) {
			calls = append(calls, fmt.Sprintf("%v@%v", ok, time.Since(start)))
		})
		time.Sleep(time.Minute)
		cancel()
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(calls) != 1 {
			t.Errorf("callbacks %v, want 1", calls)
		}
	})
}

func TestAuditReadinessNoPorts(t *testing.T) {
	r := auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "exec sleep 60", type: Service, readinessProbe: {tcpSocket: {port: %d}, periodSeconds: 1}}
  c: {sh: "echo x >> c", dependencies: s}
`, freePort()), []string{"c"}, nil, 4*time.Second, nil)
	if lines("c") != 0 {
		t.Errorf("s is never ready, c ran\n%s", r.log)
	}
}

func TestAuditK8sInterruptRunsOnSuccess(t *testing.T) {
	t.Chdir(t.TempDir())
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"kind":"PodList","apiVersion":"v1","metadata":{"resourceVersion":"1"},"items":[]}`)
	}))
	defer s.Close()
	_ = os.Mkdir("m", 0755)
	_ = os.WriteFile("config", fmt.Appendf(nil, `{apiVersion: v1, kind: Config, current-context: c, contexts: [{name: c, context: {cluster: c}}], clusters: [{name: c, cluster: {server: "%s"}}]}`, s.URL), 0644)
	t.Setenv("KUBECONFIG", "config")
	r := auditRunHere(t, `
tasks:
  k: {manifests: m, ports: "18080", lifecycle: {onSuccess: hook}}
  hook: {sh: "echo x >> hook"}
`, []string{"k"}, nil, 2*time.Second, nil)
	if lines("hook") != 0 {
		t.Errorf("never ready, interrupted; onSuccess hook ran\n%s", r.log)
	}
}

// the child process of TestAuditOrphanAfterExit
func TestAuditOrphanChild(t *testing.T) {
	if os.Getenv("AUDIT_ORPHAN") == "" {
		t.Skip("child only")
	}
	g := int32(3) // longer than the 1s exit delay of -race
	wf := &types.Workflow{TerminationGracePeriodSeconds: &g, Tasks: types.Tasks{"s": {Type: "Service",
		Sh: `sh -c 'trap "" TERM; echo $$ > pid; for i in 1 2 3 4 5 6 7 8 9 10; do sleep 1; done' >/dev/null 2>&1 & wait`}}}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(time.Second, cancel)
	_ = RunSubgraph(ctx, cancel, 0, false, log.New(os.Stdout, "", 0), wf, []string{"s"}, nil)
}

func TestAuditOrphanAfterExit(t *testing.T) {
	exe, _ := os.Executable()
	cmd := exec.Command(exe, "-test.run=TestAuditOrphanChild$")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "AUDIT_ORPHAN=1")
	out, err := cmd.CombinedOutput()
	time.Sleep(5 * time.Second) // grace period is 3s
	b, _ := os.ReadFile(cmd.Dir + "/pid")
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	stat, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if len(stat) > 0 && !strings.Contains(string(stat), ") Z ") {
		t.Errorf("kit exited (%v) and 5s later task process is alive: %.40s\n%s", err, stat, out)
	}
}
