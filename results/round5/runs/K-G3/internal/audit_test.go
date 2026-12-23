package internal

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	"sigs.k8s.io/yaml"
)

// Each test asserts the EXPECTED behaviour: a FAIL confirms a defect.

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type engine struct {
	cancel context.CancelFunc
	out    *syncBuf
	done   chan error
}

func start(t *testing.T, y string, names ...string) *engine {
	t.Helper()
	wf := &types.Workflow{}
	if err := yaml.Unmarshal([]byte(y), wf); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &engine{cancel, &syncBuf{}, make(chan error, 1)}
	go func() {
		e.done <- RunSubgraph(ctx, cancel, 0, false, log.New(e.out, "", log.Lmicroseconds), wf, names, nil)
	}()
	t.Cleanup(func() { cancel(); t.Logf("engine output:\n%s", e.out.String()) })
	return e
}

func (e *engine) wait(d time.Duration) (error, bool) {
	select {
	case err := <-e.done:
		return err, true
	case <-time.After(d):
		return nil, false
	}
}

func tmp(t *testing.T) { t.Helper(); t.Chdir(t.TempDir()) }
func lines(f string) []string {
	b, _ := os.ReadFile(f)
	return strings.Fields(string(b))
}
func count(f, w string) (n int) {
	for _, l := range lines(f) {
		if l == w {
			n++
		}
	}
	return
}
func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// a parent's onSuccess hook runs between "succeeded" and nextGen
func TestAuditDiamondHookRunsChildTwice(t *testing.T) {
	tmp(t)
	e := start(t, `
tasks:
  a: {sh: "true", lifecycle: {onSuccess: h}}
  b: {sh: "sleep 0.5"}
  c: {sh: "echo c >> trace; sleep 3", dependencies: [a, b]}
  h: {sh: "sleep 1.5"}
`, "c")
	e.wait(10 * time.Second)
	if n := count("trace", "c"); n != 1 {
		t.Errorf("c started %d times, want 1", n)
	}
}

func TestAuditAlwaysJobDelaysChildren(t *testing.T) {
	tmp(t)
	e := start(t, `
tasks:
  a: {sh: "true", restartPolicy: Always}
  c: {sh: "echo c >> trace", dependencies: [a]}
`, "c")
	begin := time.Now()
	_, ok := e.wait(12 * time.Second)
	if d := time.Since(begin); !ok || d > 2*time.Second {
		t.Errorf("child of a succeeded job: finished=%v after %v, want well under the 3s restart delay", ok, d)
	}
}

func TestAuditLivenessFailureRestarts(t *testing.T) {
	tmp(t)
	e := start(t, fmt.Sprintf(`
tasks:
  s: {type: Service, sh: "echo s >> trace; sleep 60", livenessProbe: "tcp://localhost:%d?period=1s&initialDelay=1s&failureThreshold=1"}
`, freePort(t)), "s")
	e.wait(8 * time.Second)
	if n := count("trace", "s"); n < 2 {
		t.Errorf("service started %d time(s) in 8s, want a restart after the liveness failure at 1s", n)
	}
}

func TestAuditCrashRestartSurvivesProbe(t *testing.T) {
	tmp(t)
	p := freePort(t)
	e := start(t, fmt.Sprintf(`
tasks:
  s: {sh: "echo s >> trace; exit 1", ports: "%d", readinessProbe: "tcp://localhost:%d?period=1s&initialDelay=1s&failureThreshold=2"}
`, p, p), "s")
	e.wait(8 * time.Second)
	if n := count("trace", "s"); n < 2 {
		t.Errorf("crashed service (policy Always) started %d time(s) in 8s, want >= 2", n)
	}
}

func TestAuditReadinessWithoutPorts(t *testing.T) {
	tmp(t)
	e := start(t, fmt.Sprintf(`
tasks:
  s: {sh: "sleep 60", readinessProbe: "tcp://localhost:%d?period=1s&initialDelay=1s"}
  c: {sh: "echo c >> trace", dependencies: [s]}
`, freePort(t)), "c")
	e.wait(3 * time.Second)
	if n := count("trace", "c"); n != 0 {
		t.Errorf("child ran although the readiness probe never succeeded")
	}
}

func TestAuditStalledStartingServiceUnblocksChild(t *testing.T) {
	tmp(t)
	p := freePort(t)
	e := start(t, fmt.Sprintf(`
tasks:
  s: {sh: "sleep 60", ports: "%d", stalledTimeout: 1s}
  j: {sh: "sleep 2"}
  c: {sh: "echo c >> trace", dependencies: [s, j]}
`, p), "c")
	e.wait(4 * time.Second)
	if n := count("trace", "c"); n != 0 {
		t.Errorf("child ran although service s never became ready (port never opened)")
	}
}

func TestAuditStallTimerStartsWithTask(t *testing.T) {
	tmp(t)
	e := start(t, `
tasks:
  a: {sh: "sleep 2"}
  b: {sh: "sleep 3", dependencies: [a], stalledTimeout: 1s}
`, "b")
	e.wait(8 * time.Second)
	if !strings.Contains(e.out.String(), "no output for 1s") {
		t.Errorf("b ran 3s with no output and stalledTimeout 1s, but was never marked stalled")
	}
}

func TestAuditInterruptWhileWaitingForSemaphore(t *testing.T) {
	tmp(t)
	e := start(t, `
semaphores: {m: 1}
tasks:
  a: {sh: "sleep 5", semaphore: m}
  b: {sh: "sleep 5", semaphore: m}
  onfail: {sh: "echo f >> trace"}
lifecycle: {onFailure: onfail}
`, "a", "b")
	time.Sleep(700 * time.Millisecond)
	e.cancel()
	err, _ := e.wait(8 * time.Second)
	if err != nil || count("trace", "f") != 0 {
		t.Errorf("interrupt reported as failure: err=%v, onFailure hook ran %d time(s)", err, count("trace", "f"))
	}
}

func TestAuditDevNullLog(t *testing.T) {
	tmp(t)
	e := start(t, `
tasks:
  a: {sh: "echo one; sleep 0.3; echo two; echo end >> trace", log: /dev/null}
`, "a")
	err, _ := e.wait(5 * time.Second)
	if err != nil {
		t.Errorf("successful task with log: /dev/null reported: %v", err)
	}
}

func TestAuditUnterminatedLastLine(t *testing.T) {
	tmp(t)
	e := start(t, `
tasks:
  a: {sh: "printf 'fatal-reason'"}
`, "a")
	e.wait(5 * time.Second)
	if !strings.Contains(e.out.String(), "fatal-reason") {
		t.Errorf("last line without newline never printed")
	}
}

func TestAuditPortsNumberURL(t *testing.T) {
	tmp(t)
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	p := l.Addr().(*net.TCPAddr).Port
	e := start(t, fmt.Sprintf(`
tasks:
  s: {sh: "sleep 60", ports: %d, readinessProbe: "tcp://localhost:%d?period=1s&initialDelay=1s"}
`, p, p), "s")
	e.wait(3 * time.Second)
	if strings.Contains(e.out.String(), "http://localhost:0") {
		t.Errorf("printed http://localhost:0 for ports: %d", p)
	}
}

func write(t *testing.T, f, s string) {
	t.Helper()
	if err := os.WriteFile(f, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

const watchWf = `
tasks:
  w: {type: Service, sh: "echo w >> ../trace; sleep 60", watch: [%s], targets: [%s]}
`

func watchDir(t *testing.T) {
	tmp(t)
	os.Mkdir("src", 0755)
	write(t, "src/a", "1")
}

func TestAuditWatchTargetWriteHidesSourceWrite(t *testing.T) {
	watchDir(t)
	e := start(t, `
tasks:
  w: {type: Service, sh: "echo w >> trace; sleep 60", watch: [src], targets: [src/out]}
`, "w")
	e.wait(time.Second)
	write(t, "src/a", "2")
	write(t, "src/out", "x")
	os.Remove("src/out") // so that Skip() does not apply
	e.wait(1500 * time.Millisecond)
	if n := count("trace", "w"); n < 2 {
		t.Errorf("source src/a changed, but task started %d time(s), want 2", n)
	}
}

func TestAuditWatchAtomicReplaceOfFile(t *testing.T) {
	watchDir(t)
	e := start(t, `
tasks:
  w: {type: Service, sh: "echo w >> trace; sleep 60", watch: [src/a]}
`, "w")
	e.wait(time.Second)
	write(t, "src/tmp", "2")
	os.Rename("src/tmp", "src/a")
	e.wait(time.Second)
	write(t, "src/a", "3")
	e.wait(1500 * time.Millisecond)
	if n := count("trace", "w"); n < 2 {
		t.Errorf("watched file replaced by rename, then written: task started %d time(s), want >= 2", n)
	}
}

func TestAuditWatchDeletedOrRenamed(t *testing.T) {
	watchDir(t)
	e := start(t, `
tasks:
  w: {type: Service, sh: "echo w >> trace; sleep 60", watch: [src]}
`, "w")
	e.wait(time.Second)
	os.Remove("src/a")
	e.wait(1500 * time.Millisecond)
	if n := count("trace", "w"); n < 2 {
		t.Errorf("file deleted in watched dir: task started %d time(s), want 2", n)
	}
}

func TestAuditWatchWhileStarting(t *testing.T) {
	watchDir(t)
	p := freePort(t)
	e := start(t, fmt.Sprintf(`
tasks:
  w: {sh: "echo w >> trace; sleep 60", watch: [src], ports: "%d"}
`, p), "w")
	e.wait(time.Second)
	write(t, "src/a", "2")
	e.wait(1500 * time.Millisecond)
	if n := count("trace", "w"); n < 2 {
		t.Errorf("source changed while the process was up but not ready: started %d time(s), want 2", n)
	}
}

// parent re-runs while the child service is "starting"
func TestAuditParentRerunWhileChildStarting(t *testing.T) {
	watchDir(t)
	p := freePort(t)
	e := start(t, fmt.Sprintf(`
tasks:
  build: {sh: "echo build >> trace", watch: [src]}
  s: {sh: "echo s >> trace; sleep 60", ports: "%d", dependencies: [build]}
`, p), "s")
	e.wait(time.Second)
	write(t, "src/a", "2")
	e.wait(2 * time.Second)
	if b, s := count("trace", "build"), count("trace", "s"); b != 2 || s != 2 {
		t.Errorf("build ran %d times, dependent service started %d times, want 2 and 2", b, s)
	}
}

func TestAuditGracefulTermination(t *testing.T) {
	tmp(t)
	write(t, "s.sh", "trap 'sleep 0.5; echo clean >> trace; exit 0' TERM\necho up >> trace\nwhile :; do sleep 0.1; done\n")
	e := start(t, `
terminationGracePeriodSeconds: 3
tasks:
  s: {type: Service, command: [sh, s.sh]}
`, "s")
	e.wait(time.Second)
	e.cancel()
	e.wait(6 * time.Second)
	time.Sleep(time.Second)
	if count("trace", "up") != 1 || count("trace", "clean") != 1 {
		t.Errorf("SIGTERM handler did not finish inside the 3s grace period: trace=%v", lines("trace"))
	}
}

// helper process: kit's main, which exits when RunSubgraph returns
func TestAuditHelper(t *testing.T) {
	if os.Getenv("AUDIT_HELPER") == "" {
		t.Skip()
	}
	e := start(t, `
terminationGracePeriodSeconds: 1
tasks:
  s: {type: Service, command: [sh, s.sh]}
`, "s")
	time.Sleep(time.Second)
	e.cancel()
	<-e.done
	os.Exit(0)
}

func TestAuditOrphanAfterExit(t *testing.T) {
	exe, _ := os.Executable()
	tmp(t)
	write(t, "s.sh", "(trap '' TERM; exec sleep 20) >/dev/null 2>&1 &\necho $! > pid\nsleep 20\n")
	c := exec.Command(exe, "-test.run=^TestAuditHelper$")
	c.Env = append(os.Environ(), "AUDIT_HELPER=1")
	c.Stdout, c.Stderr = io.Discard, io.Discard
	c.Run()
	time.Sleep(3 * time.Second) // grace is 1s
	var pid int
	fmt.Sscan(strings.Join(lines("pid"), ""), &pid)
	if pid > 0 && syscall.Kill(pid, 0) == nil {
		t.Errorf("descendant %d still alive 3s after kit exited (grace 1s)", pid)
		syscall.Kill(pid, syscall.SIGKILL)
	}
}

func TestAuditBackgroundChildExitZero(t *testing.T) {
	tmp(t)
	e := start(t, `
tasks:
  a: {sh: "sleep 6 & exit 0"}
`, "a")
	if err, ok := e.wait(8 * time.Second); err != nil || !ok {
		t.Errorf("job exited 0 but: ok=%v err=%v", ok, err)
	}
}

func TestAuditProbeConnClosed(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	closed := make(chan bool, 1)
	go func() {
		c, _ := l.Accept()
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, err := c.Read(make([]byte, 1))
		closed <- err == io.EOF
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, InitialDelaySeconds: 1, PeriodSeconds: 10}, func(bool, error) {})
	if !<-closed {
		t.Error("probe connection still open 3s after a successful TCP probe")
	}
}

func srvPort(s *httptest.Server) uint16 {
	return uint16(s.Listener.Addr().(*net.TCPAddr).Port)
}

func TestAuditHTTPProbeHangs(t *testing.T) {
	stop := make(chan bool)
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-stop }))
	defer s.Close()
	defer close(stop)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	called := make(chan bool, 1)
	go probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: srvPort(s)}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1}, func(ok bool, _ error) { called <- ok })
	select {
	case <-called:
	case <-time.After(15 * time.Second):
		t.Error("liveness probe of a hung server: no failure after 15s (period 1s, failureThreshold 1)")
	}
}

func TestAuditProbeCallbackAfterCancel(t *testing.T) {
	in := make(chan bool, 1)
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { in <- true; time.Sleep(time.Second) }))
	defer s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	called := make(chan bool, 1)
	go probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: srvPort(s)}, InitialDelaySeconds: 1, PeriodSeconds: 1}, func(ok bool, _ error) { called <- ok })
	<-in
	cancel()
	select {
	case ok := <-called:
		t.Errorf("callback(%v) after the run was cancelled", ok)
	case <-time.After(3 * time.Second):
	}
}

func TestAuditEmptyProbePanics(t *testing.T) {
	exe, _ := os.Executable()
	if os.Getenv("AUDIT_EMPTY") != "" {
		tmp(t)
		e := start(t, `{tasks: {s: {sh: "sleep 9", livenessProbe: {initialDelaySeconds: 1}}}}`, "s")
		e.wait(2 * time.Second)
		return
	}
	c := exec.Command(exe, "-test.run=^TestAuditEmptyProbePanics$")
	c.Env = append(os.Environ(), "AUDIT_EMPTY=1")
	if b, _ := c.CombinedOutput(); strings.Contains(string(b), "panic: probe not supported") {
		t.Error("kit process crashed: panic: probe not supported")
	}
}

func serve(t *testing.T, n int) (int, DAG[*TaskNode], chan *TaskNode) {
	d := NewDAG[*TaskNode]("x")
	for i := range n {
		k := fmt.Sprint("t", i)
		d.AddNode(k, &TaskNode{Name: k, Phase: "pending", logFile: k + ".log", mu: &sync.Mutex{}})
	}
	p := freePort(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ev := make(chan *TaskNode)
	go StartServer(ctx, p, &sync.WaitGroup{}, d, ev)
	time.Sleep(300 * time.Millisecond)
	return p, d, ev
}

func TestAuditEventsOver100Tasks(t *testing.T) {
	for _, n := range []int{100, 101} {
		p, _, _ := serve(t, n)
		c := http.Client{Timeout: 3 * time.Second}
		r, err := c.Get(fmt.Sprintf("http://localhost:%d/events", p))
		if err != nil {
			t.Errorf("%d tasks: %v", n, err)
			continue
		}
		s := bufio.NewScanner(r.Body)
		got := 0
		for got < n && s.Scan() {
			if strings.HasPrefix(s.Text(), "data:") {
				got++
			}
		}
		t.Logf("%d tasks: %d events", n, got)
		r.Body.Close()
	}
}

func TestAuditLogTailAfterRestart(t *testing.T) {
	tmp(t)
	p, _, _ := serve(t, 1)
	write(t, "t0.log", "old line one\nold line two\n")
	c := http.Client{Timeout: 5 * time.Second}
	r, err := c.Get(fmt.Sprintf("http://localhost:%d/logs/t0", p))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(500*time.Millisecond, func() { write(t, "t0.log", "new\n") }) // os.Create truncates on restart
	b, _ := io.ReadAll(r.Body)
	if !strings.Contains(string(b), "data: new") {
		t.Errorf("tail did not show output of the restarted task: %q", b)
	}
}
