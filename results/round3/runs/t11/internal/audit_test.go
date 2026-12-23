package internal

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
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

// Each test asserts the EXPECTED behaviour, so a FAIL demonstrates the defect.

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type running struct {
	log    *syncBuf
	done   chan error
	cancel context.CancelFunc
}

func start(t *testing.T, spec string, names ...string) *running {
	t.Helper()
	wf := &types.Workflow{}
	if err := yaml.Unmarshal([]byte(spec), wf); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{&syncBuf{}, make(chan error, 1), cancel}
	go func() { r.done <- RunSubgraph(ctx, cancel, 0, false, log.New(r.log, "", 0), wf, names, nil) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-r.done:
		case <-time.After(8 * time.Second):
			t.Log("RunSubgraph did not stop after cancel")
		}
	})
	return r
}

func (r *running) wait(d time.Duration) (error, bool) {
	select {
	case err := <-r.done:
		r.done <- err
		return err, true
	case <-time.After(d):
		return nil, false
	}
}

func eventually(d time.Duration, f func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return true
		}
	}
	return f()
}

func lines(f string) int { b, _ := os.ReadFile(f); return strings.Count(string(b), "\n") }

func write(t *testing.T, f, s string) {
	t.Helper()
	if err := os.WriteFile(f, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

func listen(t *testing.T) (net.Listener, int) {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, l.Addr().(*net.TCPAddr).Port
}

func TestSecondParentRerunIsNotLost(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "a.txt", "0")
	write(t, "b.txt", "0")
	start(t, `
tasks:
  a: {sh: "echo x >> a.out", watch: a.txt}
  b: {sh: "echo x >> b.out", watch: b.txt}
  c: {sh: "echo x >> c.out", dependencies: a b}
  keep: {sh: "sleep 60"}
`, "c", "keep")
	if !eventually(5*time.Second, func() bool { return lines("c.out") == 1 }) {
		t.Fatal("setup")
	}
	time.Sleep(300 * time.Millisecond)
	write(t, "a.txt", "1")
	if !eventually(5*time.Second, func() bool { return lines("c.out") == 2 }) {
		t.Fatal("setup: c not rerun for a")
	}
	time.Sleep(300 * time.Millisecond)
	write(t, "b.txt", "1")
	if !eventually(5*time.Second, func() bool { return lines("b.out") == 2 }) {
		t.Fatal("setup: b not rerun")
	}
	if !eventually(2*time.Second, func() bool { return lines("c.out") == 3 }) {
		t.Errorf("a ran %d, b ran %d, c ran %d times; want c 3", lines("a.out"), lines("b.out"), lines("c.out"))
	}
}

func TestDispatchFresh(t *testing.T) {
	d := dispatches{}
	d.record("c", map[string]int{"a": 2, "b": 1})
	if !d.fresh("c", map[string]int{"a": 2, "b": 2}) {
		t.Error("b advanced 1->2 but the child is not fresh")
	}
}

func TestManyTasksNoDeadlock(t *testing.T) {
	for _, n := range []int{1, 2, 5, 20, 100} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Chdir(t.TempDir())
			var sb strings.Builder
			sb.WriteString("tasks:\n")
			var names []string
			for i := range n {
				fmt.Fprintf(&sb, "  t%d: {}\n", i)
				names = append(names, fmt.Sprintf("t%d", i))
			}
			r := start(t, sb.String(), names...)
			if _, ok := r.wait(5 * time.Second); !ok {
				r.cancel()
				_, ok := r.wait(3 * time.Second)
				t.Errorf("%d no-op tasks: hung after 5s; stopped within 3s of cancel: %v", n, ok)
			}
		})
	}
}

func TestMutexAndSemaphoreSameName(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, `
semaphores: {db: 2}
tasks:
  a: {sh: "true", mutex: db, semaphore: db}
`, "a")
	if _, ok := r.wait(3 * time.Second); !ok {
		t.Errorf("hung:\n%s", r.log)
	}
}

func TestSemaphoreWaitCancelled(t *testing.T) {
	t.Run("shutdown", func(t *testing.T) {
		t.Chdir(t.TempDir())
		r := start(t, `
semaphores: {s: 1}
lifecycle: {onFailure: hook}
tasks:
  a: {sh: "sleep 60", semaphore: s}
  b: {sh: "sleep 60", semaphore: s}
  hook: {sh: "touch hook.ran"}
`, "a", "b")
		time.Sleep(500 * time.Millisecond)
		r.cancel()
		err, ok := r.wait(8 * time.Second)
		_, serr := os.Stat("hook.ran")
		if err != nil || !ok || serr == nil {
			t.Errorf("err=%v returned=%v onFailure hook ran=%v; want nil,true,false", err, ok, serr == nil)
		}
	})
	t.Run("watch", func(t *testing.T) {
		t.Chdir(t.TempDir())
		write(t, "w", "0")
		r := start(t, `
semaphores: {s: 1}
tasks:
  a: {sh: "sleep 60", semaphore: s}
  b: {sh: "sleep 60", semaphore: s, dependencies: d, watch: w}
  d: {sh: "sleep 0.3"}
`, "a", "b")
		if !eventually(3*time.Second, func() bool { return strings.Contains(r.log.String(), "[b] (waiting)  waiting for semaphore") }) {
			t.Fatal("setup", r.log)
		}
		write(t, "w", "1")
		if err, ok := r.wait(3 * time.Second); ok {
			t.Errorf("a file change while b waited stopped kit: %v", err)
		}
	})
}

func TestMutexWaitCancelledControl(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, `
tasks:
  a: {sh: "sleep 60", mutex: s}
  b: {sh: "sleep 60", mutex: s}
`, "a", "b")
	time.Sleep(500 * time.Millisecond)
	r.cancel()
	if err, _ := r.wait(8 * time.Second); err != nil {
		t.Error(err)
	}
}

func TestLivenessFailureRestarts(t *testing.T) {
	l, port := listen(t)
	l.Close()
	probe := fmt.Sprintf("tcp://localhost:%d?initialDelay=1s&period=1s&failureThreshold=1", port)
	t.Run("Always", func(t *testing.T) {
		t.Chdir(t.TempDir())
		r := start(t, `
terminationGracePeriodSeconds: 1
tasks:
  a: {sh: "echo x >> a.out; exec sleep 60", livenessProbe: "`+probe+`"}
`, "a")
		if !eventually(9*time.Second, func() bool { return lines("a.out") >= 2 }) {
			t.Errorf("not restarted 8s after liveness failure:\n%s", r.log)
		}
	})
	t.Run("Never", func(t *testing.T) {
		t.Chdir(t.TempDir())
		r := start(t, `
terminationGracePeriodSeconds: 1
tasks:
  a: {type: Job, sh: "exec sleep 60", livenessProbe: "`+probe+`"}
`, "a")
		err, ok := r.wait(8 * time.Second)
		if !ok || err == nil {
			t.Errorf("returned=%v err=%v; want an error for a failed task\n%s", ok, err, r.log)
		}
	})
}

func TestReadinessBlipDoesNotRerunChildren(t *testing.T) {
	t.Chdir(t.TempDir())
	var n atomic.Int32
	l, port := listen(t)
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) == 2 {
			w.WriteHeader(503)
		}
	}))
	r := start(t, fmt.Sprintf(`
tasks:
  svc: {type: Service, sh: "exec sleep 60", ports: %d, readinessProbe: "http://localhost:%d/?initialDelay=1s&period=1s&failureThreshold=20"}
  c: {sh: "echo x >> c.out", dependencies: svc}
  keep: {sh: "sleep 60"}
`, port, port), "c", "keep")
	eventually(6*time.Second, func() bool { return n.Load() >= 4 })
	time.Sleep(300 * time.Millisecond)
	if got := lines("c.out"); got != 1 {
		t.Errorf("c ran %d times after one failed probe of 20 allowed; want 1\n%s", got, r.log)
	}
}

func TestReadinessProbeWithoutPorts(t *testing.T) {
	t.Chdir(t.TempDir())
	l, port := listen(t)
	l.Close()
	r := start(t, fmt.Sprintf(`
tasks:
  svc: {sh: "exec sleep 60", readinessProbe: "tcp://localhost:%d"}
  c: {sh: "touch c.out", dependencies: svc}
`, port), "c")
	r.wait(2 * time.Second)
	if _, err := os.Stat("c.out"); err == nil {
		t.Errorf("child ran although the readiness probe never succeeded\n%s", r.log)
	}
}

func TestStalledWhileStartingBlocks(t *testing.T) {
	t.Chdir(t.TempDir())
	l, port := listen(t)
	l.Close()
	r := start(t, fmt.Sprintf(`
tasks:
  svc: {sh: "exec sleep 60", ports: %d, stalledTimeout: 200ms}
  b: {sh: "sleep 1"}
  c: {sh: "touch c.out", dependencies: svc b}
`, port), "c")
	r.wait(3 * time.Second)
	if _, err := os.Stat("c.out"); err == nil {
		t.Errorf("child ran although svc never became ready\n%s", r.log)
	}
}

func TestProbeStopsOnCancel(t *testing.T) {
	_, port := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	called := make(chan bool, 1)
	go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(port)}, InitialDelaySeconds: 1}, func(ok bool, _ error) { called <- ok })
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case ok := <-called:
		t.Errorf("callback(%v) called 0.9s after cancel", ok)
	case <-time.After(2 * time.Second):
	}
}

// synctest: the loop must be gone at once after cancel, not after its period.
func TestProbeCancelSynctest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		begin := time.Now()
		exited := make(chan time.Duration, 1)
		go func() {
			defer func() { recover(); exited <- time.Since(begin) }()
			probeLoop(ctx, types.Probe{InitialDelaySeconds: 60}, func(bool, error) {})
		}()
		synctest.Wait()
		cancel()
		if d := <-exited; d != 0 {
			t.Errorf("loop ended %v after cancel", d)
		}
	})
}

func TestStaleProbeChangesPhase(t *testing.T) {
	t.Chdir(t.TempDir())
	_, port := listen(t) // stays open
	r := start(t, fmt.Sprintf(`
tasks:
  svc: {sh: "sleep 0.3; exit 1", ports: %d, readinessProbe: "tcp://localhost:%d?initialDelay=1s"}
  c: {sh: "touch c.out", dependencies: svc}
`, port, port), "c")
	r.wait(2 * time.Second)
	if _, err := os.Stat("c.out"); err == nil {
		t.Errorf("svc process exited 1 before the probe, but the probe set it running and started c\n%s", r.log)
	}
}

func TestProbeClosesConnections(t *testing.T) {
	l, port := listen(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(port)}, InitialDelaySeconds: 1, PeriodSeconds: 1}, func(bool, error) {})
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("probe connection still open after 3s: %v", err)
	}
}

func TestHTTPProbeTimesOut(t *testing.T) {
	l, port := listen(t) // accepts in the backlog, never answers
	_ = l
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	called := make(chan struct{}, 1)
	go probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: uint16(port)}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1}, func(bool, error) { called <- struct{}{} })
	select {
	case <-called:
	case <-time.After(15 * time.Second):
		t.Error("no failure reported after 15s with period 1s, failureThreshold 1")
	}
}

func TestRestartAlwaysJobRunsChildren(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, `
tasks:
  a: {sh: "echo x >> a.out", restartPolicy: Always}
  c: {sh: "touch c.out", dependencies: a}
`, "c")
	r.wait(8 * time.Second)
	if _, err := os.Stat("c.out"); err != nil {
		t.Errorf("a succeeded %d times, c never ran\n%s", lines("a.out"), r.log)
	}
}

func TestLogDevNull(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, `
tasks:
  a: {sh: "echo hi", log: /dev/null}
`, "a")
	if err, ok := r.wait(5 * time.Second); err != nil || !ok {
		t.Errorf("err=%v returned=%v\n%s", err, ok, r.log)
	}
}

func TestPartialLastLine(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, `
tasks:
  a: {sh: "printf no-newline"}
`, "a")
	r.wait(5 * time.Second)
	if !strings.Contains(r.log.String(), "no-newline") {
		t.Errorf("output missing from log:\n%s", r.log)
	}
}

func TestServiceNeverRestartKeepsRunning(t *testing.T) {
	for _, p := range []string{"Never", "OnFailure"} {
		t.Run(p, func(t *testing.T) {
			t.Chdir(t.TempDir())
			r := start(t, `
tasks:
  a: {type: Service, sh: "exec sleep 60", restartPolicy: `+p+`}
`, "a")
			if err, ok := r.wait(3 * time.Second); ok {
				t.Errorf("kit stopped the running service: err=%v\n%s", err, r.log)
			}
		})
	}
}

func TestLowercaseServiceType(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, `
tasks:
  a: {type: service, sh: "exec sleep 60"}
  c: {sh: "touch c.out", dependencies: a}
`, "c")
	err, ok := r.wait(3 * time.Second)
	_, serr := os.Stat("c.out")
	if err == nil && serr != nil {
		t.Errorf("returned=%v, neither rejected nor treated as a service\n%s", ok, r.log)
	}
}

func TestWatchAtomicSave(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "w", "0")
	start(t, `
tasks:
  a: {sh: "echo x >> a.out", watch: w}
  keep: {sh: "sleep 60"}
`, "a", "keep")
	eventually(3*time.Second, func() bool { return lines("a.out") == 1 })
	for i := range 2 {
		time.Sleep(300 * time.Millisecond)
		write(t, "w.tmp", fmt.Sprint(i))
		os.Rename("w.tmp", "w")
	}
	time.Sleep(300 * time.Millisecond)
	write(t, "w", "plain write after the renames")
	if !eventually(2*time.Second, func() bool { return lines("a.out") > 1 }) {
		t.Error("no re-run after two rename-saves and one plain write")
	}
}

func TestWatchNewNestedDir(t *testing.T) {
	t.Chdir(t.TempDir())
	os.Mkdir("src", 0755)
	os.MkdirAll("new/deep", 0755)
	start(t, `
tasks:
  a: {sh: "echo x >> a.out", watch: src}
  keep: {sh: "sleep 60"}
`, "a", "keep")
	eventually(3*time.Second, func() bool { return lines("a.out") == 1 })
	time.Sleep(300 * time.Millisecond)
	os.Rename("new", "src/new")
	if !eventually(3*time.Second, func() bool { return lines("a.out") == 2 }) {
		t.Fatal("setup")
	}
	time.Sleep(300 * time.Millisecond)
	write(t, "src/new/deep/f", "1")
	if !eventually(2*time.Second, func() bool { return lines("a.out") == 3 }) {
		t.Error("write in src/new/deep not seen")
	}
}

func TestWatchedDirWithTargetRebuilds(t *testing.T) {
	t.Chdir(t.TempDir())
	os.Mkdir("src", 0755)
	write(t, "src/f", "0")
	old := time.Now().Add(-time.Hour)
	os.Chtimes("src/f", old, old)
	os.Chtimes("src", old, old)
	r := start(t, `
tasks:
  a: {sh: "echo x >> a.out; touch target", watch: src, targets: target}
  keep: {sh: "sleep 60"}
`, "a", "keep")
	eventually(3*time.Second, func() bool { return lines("a.out") == 1 })
	time.Sleep(300 * time.Millisecond)
	write(t, "src/f", "1")
	if !eventually(3*time.Second, func() bool { return lines("a.out") == 2 }) {
		t.Errorf("src/f is newer than target but the task did not run\n%s", r.log)
	}
}

func TestRunningURLUsesHostPort(t *testing.T) {
	t.Chdir(t.TempDir())
	_, port := listen(t)
	r := start(t, fmt.Sprintf(`
tasks:
  a: {sh: "exec sleep 60", ports: %d, readinessProbe: "tcp://localhost:%d?initialDelay=1s"}
`, port, port), "a")
	eventually(4*time.Second, func() bool { return strings.Contains(r.log.String(), "- a: ") })
	if !strings.Contains(r.log.String(), fmt.Sprintf("http://localhost:%d", port)) {
		t.Errorf("port %d missing\n%s", port, r.log)
	}
}

func TestEmptyProbeDoesNotCrash(t *testing.T) {
	if os.Getenv("AUDIT_CHILD") == "probe" {
		t.Chdir(t.TempDir())
		r := start(t, `{tasks: {a: {sh: "sleep 60", livenessProbe: {initialDelaySeconds: 1}}}}`, "a")
		r.wait(3 * time.Second)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestEmptyProbeDoesNotCrash$")
	cmd.Env = append(os.Environ(), "AUDIT_CHILD=probe")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%.600s", err, out)
	}
}

func TestUIPortInUseDoesNotPanic(t *testing.T) {
	if p := os.Getenv("AUDIT_PORT"); p != "" {
		var port int
		fmt.Sscan(p, &port)
		StartServer(context.Background(), port, &sync.WaitGroup{}, NewDAG[*TaskNode]("x"), make(chan *TaskNode))
		return
	}
	_, port := listen(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestUIPortInUseDoesNotPanic$")
	cmd.Env = append(os.Environ(), fmt.Sprintf("AUDIT_PORT=%d", port))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%.500s", err, out)
	}
}

func server(t *testing.T, dag DAG[*TaskNode]) string {
	l, port := listen(t)
	l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go StartServer(ctx, port, &sync.WaitGroup{}, dag, make(chan *TaskNode))
	u := fmt.Sprintf("http://localhost:%d", port)
	eventually(3*time.Second, func() bool {
		r, err := http.Get(u + "/dag")
		if err == nil {
			r.Body.Close()
		}
		return err == nil
	})
	return u
}

func TestEventsManyNodes(t *testing.T) {
	for _, n := range []int{100, 101} {
		dag := NewDAG[*TaskNode]("x")
		for i := range n {
			dag.AddNode(fmt.Sprint(i), &TaskNode{Name: fmt.Sprint(i)})
		}
		c := http.Client{Timeout: 2 * time.Second}
		resp, err := c.Get(server(t, dag) + "/events")
		if err != nil {
			t.Errorf("%d nodes: no response: %v", n, err)
			continue
		}
		resp.Body.Close()
	}
}

func TestLogTailAfterRestart(t *testing.T) {
	f := filepath.Join(t.TempDir(), "l")
	write(t, f, strings.Repeat("old\n", 100))
	dag := NewDAG[*TaskNode]("x")
	dag.AddNode("a", &TaskNode{Name: "a", logFile: f})
	resp, err := http.Get(server(t, dag) + "/logs/a")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b := &syncBuf{}
	go io.Copy(b, resp.Body)
	eventually(2*time.Second, func() bool { return strings.Count(b.String(), "old") == 100 })
	w, _ := os.Create(f) // as run.go does for each run
	fmt.Fprintln(w, "second-run")
	w.Close()
	if !eventually(3*time.Second, func() bool { return strings.Contains(b.String(), "second-run") }) {
		t.Error("output of the second run not streamed")
	}
}

func TestSharedHookRace(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, `
tasks:
  a: {sh: "true", lifecycle: {onSuccess: h}}
  b: {sh: "true", lifecycle: {onSuccess: h}}
  c: {sh: "true", lifecycle: {onSuccess: h}}
  d: {sh: "true", lifecycle: {onSuccess: h}}
  h: {command: [echo, aa, bb], args: [cc]}
`, "a", "b", "c", "d")
	r.wait(5 * time.Second)
}
