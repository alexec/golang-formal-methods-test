package internal

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

type wfRun struct {
	t      *testing.T
	out    *syncBuf
	cancel context.CancelFunc
	done   chan error
}

func startWF(t *testing.T, y string, names ...string) *wfRun {
	return startWFPort(t, 0, y, names...)
}

func startWFPort(t *testing.T, port int, y string, names ...string) *wfRun {
	t.Helper()
	wf := &types.Workflow{}
	if err := yaml.Unmarshal([]byte(y), wf); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &wfRun{t: t, out: &syncBuf{}, cancel: cancel, done: make(chan error, 1)}
	go func() {
		r.done <- RunSubgraph(ctx, cancel, port, false, log.New(r.out, "", log.Lmicroseconds), wf, names, nil)
	}()
	t.Cleanup(func() { cancel(); t.Log("LOG:\n" + r.out.String()) })
	return r
}

// wait reports whether the workflow ended by itself within d.
func (r *wfRun) wait(d time.Duration) (error, bool) {
	select {
	case err := <-r.done:
		return err, true
	case <-time.After(d):
		return nil, false
	}
}
func (r *wfRun) stop() error { r.cancel(); return <-r.done }

func lines(f string) int { b, _ := os.ReadFile(f); return strings.Count(string(b), "\n") }
func put(t *testing.T, f, s string) {
	t.Helper()
	if err := os.WriteFile(f, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}
func listener(t *testing.T) (net.Listener, int) {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, l.Addr().(*net.TCPAddr).Port
}
func waitFor(d time.Duration, f func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return true
		}
	}
	return f()
}

func TestA_ChildRunsOnce(t *testing.T) {
	for _, hook := range []string{"", "lifecycle: {onSuccess: h}"} {
		t.Run("hook="+hook, func(t *testing.T) {
			t.Chdir(t.TempDir())
			r := startWF(t, `
tasks:
  p1: {sh: "sleep 0.5"}
  p2: {sh: "true", `+hook+`}
  h: {sh: "sleep 1.5"}
  c: {sh: "echo x >> c.txt; sleep 3", dependencies: [p1, p2]}
`, "c")
			r.wait(15 * time.Second)
			if n := lines("c.txt"); n != 1 {
				t.Errorf("child ran %d times, want 1", n)
			}
		})
	}
}

func TestA_AlwaysJobChildren(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `
tasks:
  p: {sh: "echo p >> p.txt", restartPolicy: Always}
  c: {sh: "echo c >> c.txt", dependencies: [p]}
`, "c")
	waitFor(5*time.Second, func() bool { return lines("p.txt") > 0 })
	s := time.Now()
	ok := waitFor(12*time.Second, func() bool { return lines("c.txt") > 0 })
	d := time.Since(s)
	r.stop()
	if !ok || d > time.Second {
		t.Errorf("child started=%v %v after parent", ok, d)
	}
}

func TestA_LivenessRestart(t *testing.T) {
	t.Chdir(t.TempDir())
	l, port := listener(t)
	l.Close()
	r := startWF(t, fmt.Sprintf(`
tasks:
  s: {sh: "echo x >> s.txt; exec sleep 100", livenessProbe: "tcp://localhost:%d?period=1s&failureThreshold=1"}
`, port), "s")
	time.Sleep(8 * time.Second)
	n := lines("s.txt")
	r.stop()
	if n < 2 {
		t.Errorf("runs=%d, want a restart after the liveness failure", n)
	}
}

func TestA_ReadinessFailNever(t *testing.T) {
	t.Chdir(t.TempDir())
	l, port := listener(t)
	l.Close()
	r := startWF(t, fmt.Sprintf(`
tasks:
  s: {sh: "exec sleep 100", restartPolicy: Never, ports: "%d", readinessProbe: "tcp://localhost:%d?period=1s&failureThreshold=1"}
`, port, port), "s")
	err, ended := r.wait(8 * time.Second)
	if !ended || err == nil {
		t.Errorf("ended=%v err=%v, want ended with failed tasks error", ended, err)
	}
}

func TestA_SemaphoreCancelNotFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `
semaphores: {s: 1}
lifecycle: {onFailure: h}
tasks:
  h: {sh: "echo x > hook.txt"}
  a: {sh: "exec sleep 100", type: Service, semaphore: s}
  b: {sh: "exec sleep 100", type: Service, semaphore: s}
`, "a", "b")
	time.Sleep(time.Second)
	if err := r.stop(); err != nil || lines("hook.txt") != 0 {
		t.Errorf("interrupt gave err=%v, onFailure hook runs=%d; want nil, 0", err, lines("hook.txt"))
	}
}

func TestA_ServiceNeverStaysUp(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `
tasks:
  s: {sh: "sleep 2; echo x > s.txt", type: Service, restartPolicy: Never}
`, "s")
	r.wait(6 * time.Second)
	if lines("s.txt") != 1 {
		t.Error("service was killed as soon as it was running")
	}
}

func TestA_LogDevNull(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `
tasks:
  j: {sh: "echo hello", log: /dev/null}
`, "j")
	if err, _ := r.wait(5 * time.Second); err != nil {
		t.Errorf("job with log /dev/null: %v", err)
	}
}

func TestA_LastLineWithoutNewline(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `
tasks:
  j: {sh: "printf last-words"}
`, "j")
	r.wait(5 * time.Second)
	if !strings.Contains(r.out.String(), "last-words") {
		t.Error("output without trailing newline is not logged")
	}
}

func TestA_Stall(t *testing.T) {
	t.Run("late start", func(t *testing.T) {
		t.Chdir(t.TempDir())
		r := startWF(t, `
tasks:
  p: {sh: "sleep 2"}
  c: {sh: "sleep 4", dependencies: [p], stalledTimeout: 1s}
`, "c")
		r.wait(10 * time.Second)
		if !strings.Contains(r.out.String(), "[c] no output for 1s") {
			t.Error("c silent for 4s with stalledTimeout 1s but never stalled")
		}
	})
	t.Run("early", func(t *testing.T) {
		t.Chdir(t.TempDir())
		r := startWF(t, `
tasks:
  p: {sh: "sleep 2"}
  c: {sh: "sleep 1.5", dependencies: [p], stalledTimeout: 3s}
`, "c")
		r.wait(10 * time.Second)
		if strings.Contains(r.out.String(), "[c] no output for 3s") {
			t.Error("c ran 1.5s but was reported stalled for 3s")
		}
	})
}

func TestA_ChangeDuringStarting(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, "src", "1")
	_, port := listener(t)
	r := startWF(t, fmt.Sprintf(`
tasks:
  s: {sh: "cat src >> s.txt; echo >> s.txt; exec sleep 100", watch: src, ports: "%d"}
`, port), "s")
	time.Sleep(1 * time.Second)
	put(t, "src", "2")
	time.Sleep(9 * time.Second)
	b, _ := os.ReadFile("s.txt")
	r.stop()
	if !strings.Contains(string(b), "2") {
		t.Errorf("service never saw the change; runs saw %q", b)
	}
}

func TestA_WatchAtomicReplace(t *testing.T) {
	t.Chdir(t.TempDir())
	put(t, "src", "1")
	r := startWF(t, `
tasks:
  s: {sh: "echo x >> s.txt; exec sleep 100", watch: src, type: Service}
`, "s")
	time.Sleep(time.Second)
	put(t, "src.new", "2")
	if err := os.Rename("src.new", "src"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	n1 := lines("s.txt")
	put(t, "src", "3") // even a later in-place write
	time.Sleep(time.Second)
	n2 := lines("s.txt")
	r.stop()
	if n1 != 2 || n2 != 3 {
		t.Errorf("runs after replace=%d (want 2), after later write=%d (want 3)", n1, n2)
	}
}

func TestA_WatchMovedInTree(t *testing.T) {
	t.Chdir(t.TempDir())
	os.MkdirAll("src", 0755)
	os.MkdirAll("new/sub", 0755)
	put(t, "new/sub/f", "1")
	r := startWF(t, `
tasks:
  s: {sh: "echo x >> s.txt; exec sleep 100", watch: src, type: Service}
`, "s")
	time.Sleep(time.Second)
	os.Rename("new", "src/new")
	time.Sleep(time.Second)
	n1 := lines("s.txt")
	put(t, "src/new/sub/f", "2")
	time.Sleep(time.Second)
	n2 := lines("s.txt")
	r.stop()
	if n2 != n1+1 {
		t.Errorf("runs %d -> %d after write in nested new directory", n1, n2)
	}
}

func TestA_TargetWriteHidesSourceChange(t *testing.T) {
	t.Chdir(t.TempDir())
	os.MkdirAll("d", 0755)
	put(t, "d/src", "1")
	r := startWF(t, `
tasks:
  s: {sh: "echo x >> s.txt; exec sleep 100", watch: d, targets: d/out, type: Service}
`, "s")
	time.Sleep(time.Second)
	put(t, "d/src", "2")
	time.Sleep(20 * time.Millisecond)
	put(t, "d/out", "o")
	time.Sleep(time.Second)
	n := lines("s.txt")
	// skipping would log "queuing"/phase skipped; look for the re-run message
	r.stop()
	if !strings.Contains(r.out.String(), "d/src changed, re-running") && n < 2 {
		t.Errorf("source change lost, runs=%d", n)
	}
}

func TestA_DirWatchRebuild(t *testing.T) {
	t.Chdir(t.TempDir())
	os.MkdirAll("d", 0755)
	put(t, "d/src", "1")
	old := time.Now().Add(-time.Hour)
	os.Chtimes("d/src", old, old)
	os.Chtimes("d", old, old)
	r := startWF(t, `
tasks:
  b: {sh: "cat d/src > out", watch: d, targets: out}
  s: {sh: "exec sleep 100", type: Service, dependencies: [b]}
`, "s")
	time.Sleep(time.Second)
	put(t, "d/src", "2")
	time.Sleep(time.Second)
	b, _ := os.ReadFile("out")
	r.stop()
	if string(b) != "2" {
		t.Errorf("out=%q want 2", b)
	}
}

func TestA_AllRunningURL(t *testing.T) {
	t.Chdir(t.TempDir())
	_, port := listener(t)
	r := startWF(t, fmt.Sprintf(`
tasks:
  s: {sh: "exec sleep 100", ports: %d, readinessProbe: "tcp://localhost:%d?period=1s"}
`, port, port), "s")
	time.Sleep(3 * time.Second)
	r.stop()
	if strings.Contains(r.out.String(), "http://localhost:0") {
		t.Error("printed http://localhost:0")
	}
}

func TestA_LowercaseServiceType(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `
tasks:
  s: {sh: "exec sleep 100", type: service}
  c: {sh: "echo x > c.txt", dependencies: [s]}
`, "c")
	_, ended := r.wait(4 * time.Second)
	if !ended || lines("c.txt") != 1 {
		t.Errorf("dependent of `type: service` never ran")
	}
}

func TestA_LogCreateFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `
tasks:
  s: {sh: "exec sleep 100", type: Service, log: nodir/s.log}
`, "s")
	time.Sleep(5 * time.Second)
	n := strings.Count(r.out.String(), "failed to create log file")
	_, ended := r.wait(time.Millisecond)
	if !ended && n < 2 {
		t.Errorf("neither restarted nor exited (failures=%d)", n)
	}
	if !ended {
		r.stop()
	}
}

func TestA_GracefulStop(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `
tasks:
  s: {sh: "trap 'sleep 0.3; echo x > clean.txt; exit 0' TERM; echo up > up.txt; while :; do sleep 0.05; done", type: Service}
`, "s")
	waitFor(3*time.Second, func() bool { return lines("up.txt") > 0 })
	r.stop()
	time.Sleep(time.Second)
	if lines("clean.txt") != 1 {
		t.Error("SIGTERM handler did not finish within the 3s grace period: process was killed at once")
	}
}

func TestA_ReadinessFlapRestartsChild(t *testing.T) {
	t.Chdir(t.TempDir())
	var bad atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if bad.Swap(false) {
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	r := startWF(t, fmt.Sprintf(`
tasks:
  s: {sh: "exec sleep 100", ports: "1", readinessProbe: "http://localhost:%d/?period=1s"}
  c: {sh: "echo x >> c.txt; exec sleep 100", type: Service, dependencies: [s]}
`, srv.Listener.Addr().(*net.TCPAddr).Port), "c")
	waitFor(5*time.Second, func() bool { return lines("c.txt") == 1 })
	bad.Store(true)
	time.Sleep(4 * time.Second)
	n := lines("c.txt")
	r.stop()
	if n != 1 {
		t.Errorf("one 500 (failureThreshold 20) restarted the child: runs=%d", n)
	}
}

func TestA_ProbeClosesConnections(t *testing.T) {
	// the listener lives outside the bubble: socket waits are not durable there
	l, port := listener(t)
	accepted := make(chan net.Conn, 100)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(port)}, PeriodSeconds: 1}, func(bool, error) {})
		time.Sleep(5500 * time.Millisecond)
		cancel()
		time.Sleep(2 * time.Second)
	})
	time.Sleep(200 * time.Millisecond)
	total, open := len(accepted), 0
	for range total {
		c := <-accepted
		c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		if _, err := c.Read(make([]byte, 1)); os.IsTimeout(err) {
			open++
		}
		c.Close()
	}
	if open != 0 || total == 0 {
		t.Errorf("%d of %d probe connections still open after the probe ended", open, total)
	}
}

func TestA_ReadinessGateWithoutPorts(t *testing.T) {
	t.Chdir(t.TempDir())
	l, port := listener(t)
	l.Close() // never ready
	r := startWF(t, fmt.Sprintf(`
tasks:
  s: {sh: "exec sleep 100", readinessProbe: "tcp://localhost:%d?period=1s"}
  c: {sh: "echo x > c.txt", dependencies: [s]}
`, port), "c")
	r.wait(3 * time.Second)
	r.stopIfRunning()
	if lines("c.txt") != 0 {
		t.Error("child ran although the readiness probe never succeeded")
	}
}

func (r *wfRun) stopIfRunning() { r.cancel(); r.wait(5 * time.Second) }

func TestA_SharedHookArgsRace(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `
tasks:
  a: {sh: "true", lifecycle: {onSuccess: h}}
  b: {sh: "true", lifecycle: {onSuccess: h}}
  h: {command: [sh, -c, "echo hook"], args: [z]}
`, "a", "b")
	r.wait(5 * time.Second)
}

func TestA_ProbeStaleCallback(t *testing.T) {
	release := make(chan struct{})
	in := make(chan struct{}, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { in <- struct{}{}; <-release }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	var called atomic.Bool
	go probeLoop(ctx, types.Probe{PeriodSeconds: 1, HTTPGet: &types.HTTPGetAction{Port: uint16(srv.Listener.Addr().(*net.TCPAddr).Port)}}, func(bool, error) { called.Store(true) })
	<-in
	cancel() // the run ended
	time.Sleep(100 * time.Millisecond)
	close(release)
	time.Sleep(500 * time.Millisecond)
	if called.Load() {
		t.Error("callback(ready) invoked after the run was cancelled")
	}
}

func TestA_ServerEventsManyNodes(t *testing.T) {
	for _, n := range []int{100, 101} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			l, port := listener(t)
			l.Close()
			dag := NewDAG[*TaskNode]("x")
			for i := range n {
				name := fmt.Sprint("t", i)
				dag.AddNode(name, &TaskNode{Name: name})
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go StartServer(ctx, port, &sync.WaitGroup{}, dag, make(chan *TaskNode))
			time.Sleep(300 * time.Millisecond)
			c := http.Client{Timeout: 2 * time.Second}
			resp, err := c.Get(fmt.Sprintf("http://localhost:%d/events", port))
			if err != nil {
				t.Fatalf("no response: %v", err)
			}
			resp.Body.Close()
		})
	}
}

func TestA_ServerLogsAfterRerunAndLongLine(t *testing.T) {
	read := func(t *testing.T, first, second, want string) {
		f := filepath.Join(t.TempDir(), "l.log")
		put(t, f, first)
		l, port := listener(t)
		l.Close()
		dag := NewDAG[*TaskNode]("x")
		dag.AddNode("a", &TaskNode{Name: "a", logFile: f})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go StartServer(ctx, port, &sync.WaitGroup{}, dag, make(chan *TaskNode))
		time.Sleep(300 * time.Millisecond)
		c := http.Client{Timeout: 4 * time.Second}
		resp, err := c.Get(fmt.Sprintf("http://localhost:%d/logs/a", port))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if second != "" {
			time.AfterFunc(500*time.Millisecond, func() { put(t, f, second) }) // os.Create semantics, as run.go
		}
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			if strings.Contains(sc.Text(), want) {
				return
			}
		}
		t.Errorf("%q never streamed", want)
	}
	t.Run("rerun", func(t *testing.T) { read(t, "a long line of the first run\n", "second\n", "second") })
	t.Run("longline", func(t *testing.T) { read(t, "ok\n"+strings.Repeat("y", 70000)+"\nafter\n", "", "after") })
}

func TestA_PortInUse(t *testing.T) {
	if p := os.Getenv("AUDIT_PORT"); p != "" {
		var port int
		fmt.Sscan(p, &port)
		wf := &types.Workflow{Tasks: types.Tasks{"s": {Sh: "echo $$ > pid; exec sleep 5", Type: "Service"}}}
		ctx, cancel := context.WithCancel(context.Background())
		RunSubgraph(ctx, cancel, port, false, log.Default(), wf, []string{"s"}, nil)
		return
	}
	_, port := listener(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestA_PortInUse$", "-test.timeout=8s")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), fmt.Sprintf("AUDIT_PORT=%d", port), "PWD="+cmd.Dir)
	b, _ := cmd.CombinedOutput()
	if strings.Contains(string(b), "panic: listen tcp") {
		t.Errorf("port in use crashes the process:\n%s", b)
	}
}

func TestA_WaitGroupRace(t *testing.T) {
	for range 20 {
		t.Chdir(t.TempDir())
		l, port := listener(t)
		l.Close()
		r := startWFPort(t, port, `tasks: {j: {sh: "true"}}`, "j")
		r.wait(5 * time.Second)
	}
}

func TestA_ProbeHangingServer(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var called atomic.Bool
	go probeLoop(ctx, types.Probe{PeriodSeconds: 1, FailureThreshold: 1, HTTPGet: &types.HTTPGetAction{Port: uint16(srv.Listener.Addr().(*net.TCPAddr).Port)}}, func(bool, error) { called.Store(true) })
	time.Sleep(15 * time.Second)
	if !called.Load() {
		t.Error("server hung for 14s, period 1s, failureThreshold 1: probe never reported failure")
	}
}

func TestA_SemaphoreZero(t *testing.T) {
	t.Chdir(t.TempDir())
	r := startWF(t, `{semaphores: {s: 0}, tasks: {j: {sh: "true", semaphore: s}}}`, "j")
	if _, ended := r.wait(4 * time.Second); !ended {
		t.Error("semaphore with 0 seats accepted; job waits for ever")
	}
}
