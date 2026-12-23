package internal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kitproj/kit/internal/types"
	"sigs.k8s.io/yaml"
)

type sbuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *sbuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *sbuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type running struct {
	out    *sbuf
	cancel context.CancelFunc
	done   chan error
	ctx    context.Context
}

// start runs the workflow in a fresh directory. prep runs in that directory first.
func start(t *testing.T, port int, y string, names ...string) *running {
	t.Helper()
	var wf types.Workflow
	if err := yaml.Unmarshal([]byte(y), &wf); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{&sbuf{}, cancel, make(chan error, 1), ctx}
	go func() { r.done <- RunSubgraph(ctx, cancel, port, false, log.New(r.out, "", 0), &wf, names, nil) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-r.done:
		case <-time.After(10 * time.Second):
			t.Error("shutdown hang")
		}
		t.Logf("output:\n%s", r.out)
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
func lines(f string) int { b, _ := os.ReadFile(f); return strings.Count(string(b), "\n") }
func until(d time.Duration, f func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return true
		}
	}
	return f()
}
func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}
func inTemp(t *testing.T) { t.Chdir(t.TempDir()) }

// A change that arrives while a parent blocks the task must not disable watching.
func TestAuditWatchAfterBlockedEvent(t *testing.T) {
	inTemp(t)
	os.WriteFile("src", []byte("0"), 0600)
	start(t, 0, `
tasks:
  parent: {sh: "sleep 1"}
  child: {sh: "echo x >> runs", watch: src, dependencies: parent}
  keep: {sh: "sleep 60", type: Service}
`, "child", "keep")
	time.Sleep(300 * time.Millisecond)
	os.WriteFile("src", []byte("1"), 0600) // blocked by parent
	if !until(3*time.Second, func() bool { return lines("runs") == 1 }) {
		t.Fatal("child did not run")
	}
	time.Sleep(300 * time.Millisecond)
	os.WriteFile("src", []byte("2"), 0600)
	if !until(3*time.Second, func() bool { return lines("runs") == 2 }) {
		t.Fatalf("change after a blocked event was ignored, runs=%d", lines("runs"))
	}
}

// control for the test above: no change while blocked
func TestAuditWatchControl(t *testing.T) {
	inTemp(t)
	os.WriteFile("src", []byte("0"), 0600)
	start(t, 0, `
tasks:
  parent: {sh: "sleep 1"}
  child: {sh: "echo x >> runs", watch: src, dependencies: parent}
  keep: {sh: "sleep 60", type: Service}
`, "child", "keep")
	if !until(3*time.Second, func() bool { return lines("runs") == 1 }) {
		t.Fatal("child did not run")
	}
	time.Sleep(300 * time.Millisecond)
	os.WriteFile("src", []byte("2"), 0600)
	if !until(3*time.Second, func() bool { return lines("runs") == 2 }) {
		t.Fatal("control failed")
	}
}
func TestAuditWatchAtomicSave(t *testing.T) {
	inTemp(t)
	os.WriteFile("src", []byte("0"), 0600)
	start(t, 0, `
tasks:
  job: {sh: "echo x >> runs", watch: src}
  keep: {sh: "sleep 60", type: Service}
`, "job", "keep")
	until(3*time.Second, func() bool { return lines("runs") == 1 })
	time.Sleep(300 * time.Millisecond)
	os.WriteFile("src.tmp", []byte("1"), 0600)
	os.Rename("src.tmp", "src")
	time.Sleep(500 * time.Millisecond)
	os.WriteFile("src", []byte("2"), 0600)
	if !until(2*time.Second, func() bool { return lines("runs") >= 2 }) {
		t.Fatalf("no rerun after atomic save and a later plain write, runs=%d", lines("runs"))
	}
}

func TestAuditSemaphoreCancelledRerun(t *testing.T) {
	inTemp(t)
	os.WriteFile("src", []byte("0"), 0600)
	r := start(t, 0, `
semaphores: {s: 1}
tasks:
  holder: {sh: "touch held; sleep 3", semaphore: s}
  waiter: {sh: "echo x >> runs", semaphore: s, watch: src, dependencies: gate}
  gate: {sh: "sleep 0.5"}
`, "holder", "waiter")
	time.Sleep(time.Second)
	os.WriteFile("src", []byte("1"), 0600)
	err, ok := r.wait(6 * time.Second)
	if !ok || err != nil {
		t.Fatalf("file change while waiting for a semaphore: done=%v err=%v", ok, err)
	}
}
func TestAuditSemaphoreShutdown(t *testing.T) {
	inTemp(t)
	r := start(t, 0, `
semaphores: {s: 1}
tasks:
  a: {sh: "sleep 60", semaphore: s}
  b: {sh: "sleep 60", semaphore: s}
`, "a", "b")
	time.Sleep(500 * time.Millisecond)
	r.cancel()
	if err, _ := r.wait(6 * time.Second); err != nil {
		t.Fatalf("interrupt reported as failure: %v", err)
	}
}

func TestAuditLivenessRestart(t *testing.T) {
	inTemp(t)
	start(t, 0, fmt.Sprintf(`
tasks:
  svc:
    sh: "echo x >> runs; exec sleep 60"
    livenessProbe: {tcpSocket: {port: %d}, initialDelaySeconds: 1, periodSeconds: 1, failureThreshold: 1}
`, freePort(t)), "svc")
	if !until(8*time.Second, func() bool { return lines("runs") >= 2 }) {
		t.Fatalf("service was not restarted after its liveness probe failed, runs=%d", lines("runs"))
	}
}
func TestAuditServiceNotAlwaysExits(t *testing.T) {
	for _, p := range []string{"Never", "OnFailure"} {
		t.Run(p, func(t *testing.T) {
			inTemp(t)
			r := start(t, 0, `tasks: {svc: {type: Service, sh: "exec sleep 60", restartPolicy: `+p+`}}`, "svc")
			if err, ok := r.wait(2 * time.Second); ok {
				t.Fatalf("kit stopped a running service at once, err=%v", err)
			}
		})
	}
}
func TestAuditStalledStartingUnblocksChild(t *testing.T) {
	inTemp(t)
	start(t, 0, fmt.Sprintf(`
tasks:
  svc: {sh: "exec sleep 60", ports: "%d", stalledTimeout: 1s}
  job: {sh: "sleep 2"}
  child: {sh: "touch childran", dependencies: [svc, job]}
`, freePort(t)), "child")
	if until(4*time.Second, func() bool { _, err := os.Stat("childran"); return err == nil }) {
		t.Fatal("child ran though svc never became ready (no listener)")
	}
}
func TestAuditHookDuplicateChild(t *testing.T) {
	inTemp(t)
	start(t, 0, `
tasks:
  a: {sh: "true", lifecycle: {onSuccess: hook}}
  hook: {sh: "sleep 2"}
  b: {sh: "sleep 0.5"}
  child: {sh: "echo x >> runs; sleep 0.2", dependencies: [a, b]}
  keep: {sh: "sleep 60", type: Service}
`, "child", "keep")
	time.Sleep(4 * time.Second)
	if n := lines("runs"); n != 1 {
		t.Fatalf("child ran %d times, want 1", n)
	}
}
func TestAuditDevNullLog(t *testing.T) {
	inTemp(t)
	r := start(t, 0, `tasks: {job: {sh: "echo hi", log: /dev/null}}`, "job")
	if err, ok := r.wait(3 * time.Second); !ok || err != nil {
		t.Fatalf("done=%v err=%v", ok, err)
	}
}
func TestAuditNoTrailingNewline(t *testing.T) {
	inTemp(t)
	r := start(t, 0, `tasks: {job: {sh: "printf LASTWORDS"}}`, "job")
	r.wait(3 * time.Second)
	if !strings.Contains(r.out.String(), "LASTWORDS") {
		t.Fatal("last line without newline was dropped")
	}
}
func TestAuditPortURL(t *testing.T) {
	inTemp(t)
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	p := l.Addr().(*net.TCPAddr).Port
	r := start(t, 0, fmt.Sprintf(`tasks: {svc: {sh: "exec sleep 60", ports: %d, readinessProbe: "tcp://localhost:%d?initialDelay=1s"}}`, p, p), "svc")
	until(4*time.Second, func() bool { return strings.Contains(r.out.String(), "http://localhost:") })
	if !strings.Contains(r.out.String(), fmt.Sprintf("http://localhost:%d", p)) {
		t.Fatal("wrong URL logged")
	}
}
func TestAuditGracefulStop(t *testing.T) {
	inTemp(t)
	r := start(t, 0, `
terminationGracePeriodSeconds: 3
tasks: {svc: {type: Service, sh: "trap 'touch graceful; exit 0' TERM; touch up; while :; do sleep 0.1; done"}}`, "svc")
	until(3*time.Second, func() bool { _, err := os.Stat("up"); return err == nil })
	r.cancel()
	r.wait(6 * time.Second)
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat("graceful"); err != nil {
		t.Fatal("TERM handler did not run: process was killed without its grace period")
	}
}
func TestAuditOrphanAfterReturn(t *testing.T) {
	inTemp(t)
	r := start(t, 0, `
terminationGracePeriodSeconds: 2
tasks: {svc: {type: Service, sh: "sh -c 'trap \"\" TERM; echo $$ > pid; while :; do sleep 0.1; done' >/dev/null 2>&1 & wait"}}`, "svc")
	until(3*time.Second, func() bool { return lines("pid") == 1 })
	r.cancel()
	r.wait(6 * time.Second)
	b, _ := os.ReadFile("pid")
	if exec.Command("sh", "-c", "kill -0 "+string(b)).Run() == nil {
		t.Fatalf("RunSubgraph returned while child %s of the task still runs (SIGKILL is only sent by a goroutine that kit does not wait for)", strings.TrimSpace(string(b)))
	}
}
func TestAuditLogDirFailureNoRestart(t *testing.T) {
	inTemp(t)
	r := start(t, 0, `tasks: {svc: {type: Service, sh: "echo x >> runs; sleep 60", log: d/x.log}}`, "svc")
	time.Sleep(500 * time.Millisecond)
	os.Mkdir("d", 0755)
	if !until(4500*time.Millisecond, func() bool { return lines("runs") > 0 }) {
		t.Fatalf("restartPolicy Always task not retried: %s", r.out)
	}
}

type rt func(*http.Request) (*http.Response, error)

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func withTransport(t *testing.T, f rt) {
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = f
	t.Cleanup(func() { http.DefaultClient.Transport = old })
}
func resp(c int) *http.Response {
	return &http.Response{StatusCode: c, Status: fmt.Sprint(c), Body: io.NopCloser(strings.NewReader(""))}
}

var hp = types.Probe{HTTPGet: &types.HTTPGetAction{Port: 1}, PeriodSeconds: 1, FailureThreshold: 3}

func TestAuditProbeBlip(t *testing.T) {
	n := 0
	withTransport(t, func(*http.Request) (*http.Response, error) {
		n++
		if n == 3 {
			return resp(500), nil
		}
		return resp(200), nil
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		ready, bad := 0, 0
		go probeLoop(ctx, hp, func(ok bool, _ error) {
			if ok {
				ready++
			} else {
				bad++
			}
		})
		time.Sleep(10 * time.Second)
		cancel()
		time.Sleep(5 * time.Second)
		if ready != 1 {
			t.Fatalf("ready callbacks=%d failure callbacks=%d; want 1 ready", ready, bad)
		}
	})
}
func TestAuditProbeHang(t *testing.T) {
	withTransport(t, func(r *http.Request) (*http.Response, error) {
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(2 * time.Hour):
			return nil, errors.New("late")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var bad atomic.Int32
		go probeLoop(ctx, hp, func(ok bool, _ error) { bad.Add(1) })
		time.Sleep(time.Hour)
		if bad.Load() == 0 {
			t.Error("a server that hangs for 1h never fails the probe")
		}
		cancel()
		time.Sleep(3 * time.Hour)
	})
}
func TestAuditProbeCallbackAfterCancel(t *testing.T) {
	withTransport(t, func(r *http.Request) (*http.Response, error) {
		time.Sleep(2 * time.Second)
		return resp(200), nil
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		go probeLoop(ctx, hp, func(bool, error) { calls++ })
		time.Sleep(2 * time.Second)
		cancel() // the request is in flight
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if calls != 0 {
			t.Fatal("callback ran after the run was cancelled")
		}
	})
}

// a readiness blip must not restart the dependants
func TestAuditBlipRestartsChildren(t *testing.T) {
	inTemp(t)
	var n atomic.Int32
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) == 3 {
			w.WriteHeader(500)
		}
	}))
	start(t, 0, fmt.Sprintf(`
tasks:
  svc: {type: Service, sh: "exec sleep 60", ports: "%d", readinessProbe: "http://localhost:%d/?initialDelay=1s&period=1s"}
  child: {type: Service, sh: "echo x >> runs; exec sleep 60", dependencies: svc}
`, 1, l.Addr().(*net.TCPAddr).Port), "child")
	time.Sleep(6 * time.Second)
	if k := lines("runs"); k != 1 {
		t.Fatalf("child started %d times", k)
	}
}
func TestAuditTCPProbeLeak(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	var closed, opened atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			opened.Add(1)
			go func() { io.Copy(io.Discard, c); closed.Add(1) }()
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, PeriodSeconds: 1}, func(bool, error) {})
	time.Sleep(3500 * time.Millisecond)
	cancel()
	time.Sleep(1200 * time.Millisecond)
	if closed.Load() == 0 {
		t.Fatalf("opened %d connections, closed 0", opened.Load())
	}
}

func serve(t *testing.T, nodes map[string]*TaskNode) string {
	p := freePort(t)
	d := NewDAG[*TaskNode]("x")
	d.Nodes = nodes
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go StartServer(ctx, p, &sync.WaitGroup{}, d, make(chan *TaskNode))
	u := fmt.Sprintf("http://localhost:%d", p)
	until(2*time.Second, func() bool {
		r, err := http.Get(u + "/dag")
		if err == nil {
			r.Body.Close()
		}
		return err == nil
	})
	return u
}
func TestAuditEvents101(t *testing.T) {
	for _, n := range []int{100, 101} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			m := map[string]*TaskNode{}
			for i := range n {
				m[fmt.Sprint(i)] = &TaskNode{Name: fmt.Sprint(i), mu: &sync.Mutex{}}
			}
			ctx, c := context.WithTimeout(context.Background(), 2*time.Second)
			defer c()
			req, _ := http.NewRequestWithContext(ctx, "GET", serve(t, m)+"/events", nil)
			r, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			r.Body.Close()
		})
	}
}
func TestAuditDagRace(t *testing.T) {
	m := map[string]*TaskNode{"a": {Name: "a", mu: &sync.Mutex{}, Task: types.Task{Ports: types.Ports{{ContainerPort: 9}, {ContainerPort: 8, HostPort: 8}, {ContainerPort: 7, HostPort: 7}}}}}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { json.Marshal(m["a"]) })
	}
	wg.Wait()
}
func logLines(t *testing.T, u string) chan string {
	ch := make(chan string, 100)
	r, err := http.Get(u + "/logs/a")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Body.Close() })
	go func() {
		s := bufio.NewScanner(r.Body)
		s.Buffer(nil, 1<<20)
		for s.Scan() {
			ch <- s.Text()
		}
		close(ch)
	}()
	return ch
}
func sawLine(ch chan string, want string, d time.Duration) bool {
	to := time.After(d)
	for {
		select {
		case l, ok := <-ch:
			if !ok {
				return false
			}
			if strings.Contains(l, want) {
				return true
			}
		case <-to:
			return false
		}
	}
}
func TestAuditLogTailTruncate(t *testing.T) {
	inTemp(t)
	os.WriteFile("l", []byte("first run, a fairly long line\n"), 0600)
	ch := logLines(t, serve(t, map[string]*TaskNode{"a": {Name: "a", mu: &sync.Mutex{}, logFile: "l"}}))
	if !sawLine(ch, "first", 2*time.Second) {
		t.Fatal("setup")
	}
	os.WriteFile("l", []byte("SECOND\n"), 0600) // os.Create on the next run truncates
	if !sawLine(ch, "SECOND", 3*time.Second) {
		t.Fatal("tail lost the output of the second run")
	}
}
func TestAuditLogTailLongLine(t *testing.T) {
	inTemp(t)
	os.WriteFile("l", []byte("ok\n"+strings.Repeat("z", 70000)+"\nAFTER\n"), 0600)
	ch := logLines(t, serve(t, map[string]*TaskNode{"a": {Name: "a", mu: &sync.Mutex{}, logFile: "l"}}))
	if !sawLine(ch, "AFTER", 3*time.Second) {
		t.Fatal("output after a >64KiB line is never sent")
	}
}

// child process helpers: these inputs crash the whole process
func crash(t *testing.T, name string) {
	c := exec.Command(os.Args[0], "-test.run=^"+name+"$", "-test.timeout=20s")
	c.Env = append(os.Environ(), "AUDIT_CHILD=1")
	b, err := c.CombinedOutput()
	if strings.Contains(string(b), "panic:") {
		s := string(b)
		s = s[strings.Index(s, "panic:"):]
		t.Fatalf("process crashed: %v\n%.900s", err, s)
	}
}
func TestAuditCrashEmptyProbe(t *testing.T) {
	if os.Getenv("AUDIT_CHILD") == "" {
		crash(t, t.Name())
		return
	}
	inTemp(t)
	r := start(t, 0, `tasks: {svc: {sh: "exec sleep 30", livenessProbe: {initialDelaySeconds: 1}}}`, "svc")
	r.wait(3 * time.Second)
}
func TestAuditCrashPortInUse(t *testing.T) {
	if os.Getenv("AUDIT_CHILD") == "" {
		crash(t, t.Name())
		return
	}
	inTemp(t)
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	r := start(t, l.Addr().(*net.TCPAddr).Port, `tasks: {svc: {type: Service, sh: "exec sleep 30"}}`, "svc")
	r.wait(3 * time.Second)
}
func TestAuditWatcherSpinAfterSetupError(t *testing.T) {
	inTemp(t)
	// many valid tasks and one whose watch path is missing
	y := "tasks:\n  bad: {sh: 'true', watch: missing}\n"
	names := []string{"bad"}
	for i := range 30 {
		y += fmt.Sprintf("  t%d: {sh: 'true'}\n", i)
		names = append(names, fmt.Sprintf("t%d", i))
	}
	r := start(t, 0, y, names...)
	err, _ := r.wait(2 * time.Second)
	cpu := func() string { b, _ := os.ReadFile("/proc/self/stat"); f := strings.Fields(string(b)); return f[13] }
	var a, b int
	fmt.Sscan(cpu(), &a)
	time.Sleep(time.Second)
	fmt.Sscan(cpu(), &b)
	if b-a > 50 {
		t.Fatalf("err=%v; after return the process used %d CPU ticks (1/100 s) in 1 s idle", err, b-a)
	}
}

// Repeats the schedule of TestAuditSemaphoreCancelledRerun: the poison pill of
// the superseded run can be read while the phase is still "failed".
func TestAuditSemaphoreRerunStress(t *testing.T) {
	bad := 0
	const n = 40
	var wg sync.WaitGroup
	var mu sync.Mutex
	inTemp(t)
	for i := range n {
		wg.Go(func() {
			f := fmt.Sprintf("src%d", i)
			os.WriteFile(f, []byte("0"), 0600)
			var wf types.Workflow
			yaml.Unmarshal([]byte(fmt.Sprintf(`
semaphores: {s: 1}
tasks:
  holder%d: {sh: "sleep 2", semaphore: s}
  gate%d: {sh: "sleep 0.5"}
  waiter%d: {sh: "true", semaphore: s, watch: %s, dependencies: gate%d}
`, i, i, i, f, i)), &wf)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			time.AfterFunc(1200*time.Millisecond, func() { os.WriteFile(f, []byte("1"), 0600) })
			err := RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), &wf, []string{fmt.Sprintf("holder%d", i), fmt.Sprintf("waiter%d", i)}, nil)
			if err != nil || ctx.Err() == nil {
				mu.Lock()
				bad++
				t.Log(err)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if bad > 0 {
		t.Fatalf("%d of %d workflows failed because a file changed while a task waited for a semaphore", bad, n)
	}
}

// UI enabled, real workflow, race detector: polls /dag while tasks run.
func TestAuditServerRace(t *testing.T) {
	inTemp(t)
	p := freePort(t)
	r := start(t, p, `tasks: {svc: {type: Service, sh: "exec sleep 60", ports: ["9100:9100", "9000:9000"], restartPolicy: Always}}`, "svc")
	u := fmt.Sprintf("http://localhost:%d/dag", p)
	until(2*time.Second, func() bool {
		x, err := http.Get(u)
		if err == nil {
			x.Body.Close()
		}
		return err == nil
	})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 20 {
				if x, err := http.Get(u); err == nil {
					io.Copy(io.Discard, x.Body)
					x.Body.Close()
				}
			}
		})
	}
	wg.Wait()
	r.cancel()
	r.wait(5 * time.Second)
}

// A rerun must not start while processes of the previous run are alive.
func TestAuditRerunOverlap(t *testing.T) {
	inTemp(t)
	os.WriteFile("src", []byte("0"), 0600)
	start(t, 0, `
tasks: {svc: {type: Service, watch: src, sh: "[ -f pid ] && kill -0 $(cat pid) && touch overlap; sh -c 'trap \"\" TERM; echo $$ > pid; while :; do sleep 0.1; done' >/dev/null 2>&1 & wait"}}`, "svc")
	until(3*time.Second, func() bool { return lines("pid") == 1 })
	time.Sleep(300 * time.Millisecond)
	os.WriteFile("src", []byte("1"), 0600)
	if until(3*time.Second, func() bool { _, err := os.Stat("overlap"); return err == nil }) {
		t.Fatal("new run started while a process of the old run was alive")
	}
}

// kit --skip svc svc: a skipped service keeps the default policy Always.
func TestAuditSkippedServiceNeverExits(t *testing.T) {
	inTemp(t)
	var wf types.Workflow
	yaml.Unmarshal([]byte(`tasks: {svc: {type: Service, sh: "sleep 60"}}`), &wf)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out := &sbuf{}
	RunSubgraph(ctx, cancel, 0, false, log.New(out, "", 0), &wf, []string{"svc"}, []string{"svc"})
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("all tasks skipped but kit kept running:\n%s", out)
	}
}

// The mutex wait ignores cancellation, so a superseded run still starts children.
func TestAuditCancelledMutexWaiterQueuesChildren(t *testing.T) {
	inTemp(t)
	os.WriteFile("src", []byte("0"), 0600)
	start(t, 0, `
tasks:
  gate: {sh: "sleep 0.3"}
  holder: {sh: "sleep 2", mutex: auditm}
  svc: {type: Service, sh: "exec sleep 60", mutex: auditm, watch: src, dependencies: gate}
  child: {type: Service, sh: "echo x >> runs; exec sleep 60", dependencies: svc}
`, "holder", "child")
	time.Sleep(time.Second)
	os.WriteFile("src", []byte("1"), 0600)
	time.Sleep(3 * time.Second)
	if n := lines("runs"); n != 1 {
		t.Fatalf("child started %d times, want 1", n)
	}
}
