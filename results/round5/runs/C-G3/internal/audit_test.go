package internal

// Audit tests. Each asserts the EXPECTED behaviour, so a FAIL confirms a defect.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type result struct {
	err  error
	log  string
	took time.Duration
	ctx  error // non-nil if the test timeout, not kit, ended the run
}

// run executes a workflow until it exits or until d, then cancels like Ctrl-C.
func run(t *testing.T, d time.Duration, port int, wf *types.Workflow, during func(), names ...string) result {
	t.Helper()
	if wf.TerminationGracePeriodSeconds == nil {
		g := int32(1)
		wf.TerminationGracePeriodSeconds = &g
	}
	out := &syncBuf{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timedOut := atomic.Bool{}
	tm := time.AfterFunc(d, func() { timedOut.Store(true); cancel() })
	defer tm.Stop()
	if during != nil {
		go during()
	}
	s := time.Now()
	err := RunSubgraph(ctx, cancel, port, false, log.New(out, "", 0), wf, names, nil)
	r := result{err: err, log: out.String(), took: time.Since(s)}
	if timedOut.Load() {
		r.ctx = context.DeadlineExceeded
	}
	return r
}

func lines(p string) int { b, _ := os.ReadFile(p); return strings.Count(string(b), "\n") }

func freePort(t *testing.T) uint16 {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return uint16(l.Addr().(*net.TCPAddr).Port)
}

// P1: noctx probe.go:27. The probe connection is never closed.
func TestAuditProbeConnClosed(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	var open, total atomic.Int32
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			total.Add(1)
			open.Add(1)
			go func() { _, _ = io.Copy(io.Discard, c); open.Add(-1); c.Close() }()
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, PeriodSeconds: 1}, func(bool, error) {})
	time.Sleep(4500 * time.Millisecond)
	cancel()
	time.Sleep(1200 * time.Millisecond)
	if open.Load() > 0 {
		t.Errorf("%d of %d probe connections still open after the loop ended", open.Load(), total.Load())
	}
}

// P2: noctx probe.go:30. A server that accepts and never answers must fail the probe.
func TestAuditProbeHTTPHang(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var bad atomic.Int32
	ret := make(chan struct{})
	go func() {
		probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, PeriodSeconds: 1, FailureThreshold: 1},
			func(ok bool, _ error) { bad.Add(1) })
		close(ret)
	}()
	time.Sleep(12 * time.Second)
	if bad.Load() == 0 {
		t.Errorf("failureThreshold=1, period=1s: no failure reported after 12s against a hung server")
	}
	cancel()
	select {
	case <-ret:
	case <-time.After(3 * time.Second):
		t.Errorf("probe loop did not stop within 3s of cancel")
	}
}

// S1: mnd server.go:78. More than 100 tasks.
func TestAuditEventsManyTasks(t *testing.T) {
	for _, n := range []int{100, 101} {
		dag := NewDAG[*TaskNode]("x")
		for i := 0; i < n; i++ {
			k := fmt.Sprint("t", i)
			dag.AddNode(k, &TaskNode{Name: k, Phase: "pending"})
		}
		port := freePort(t)
		ctx, cancel := context.WithCancel(context.Background())
		go StartServer(ctx, int(port), &sync.WaitGroup{}, dag, make(chan *TaskNode))
		time.Sleep(200 * time.Millisecond)
		rctx, rc := context.WithTimeout(ctx, 2*time.Second)
		req, _ := http.NewRequestWithContext(rctx, "GET", fmt.Sprintf("http://localhost:%d/events", port), nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Errorf("%d tasks: no response from /events in 2s: %v", n, err)
		} else {
			resp.Body.Close()
		}
		rc()
		cancel()
	}
}

// T1: gosec G115 ports.go:33.
func TestAuditPortsOverflow(t *testing.T) {
	for _, in := range []string{`65616`, `70000`, `-1`} {
		var p types.Ports
		if err := json.Unmarshal([]byte(in), &p); err == nil {
			t.Errorf("ports: %s accepted as %v", in, p)
		}
	}
	var p types.Ports
	if err := json.Unmarshal([]byte(`"70000"`), &p); err == nil {
		t.Errorf("string form accepted")
	}
}

// T2: same line; HostPort is left 0 and run.go:334 prints it raw.
func TestAuditPortURL(t *testing.T) {
	t.Chdir(t.TempDir())
	port := freePort(t)
	var ports types.Ports
	_ = json.Unmarshal([]byte(fmt.Sprint(port)), &ports)
	l, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	wf := &types.Workflow{Tasks: types.Tasks{"a": {Sh: "sleep 30", Ports: ports,
		ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: port}, PeriodSeconds: 1}}}}
	r := run(t, 3*time.Second, 0, wf, nil, "a")
	if strings.Contains(r.log, "http://localhost:0") {
		t.Errorf("port %d printed as http://localhost:0", port)
	}
}

// R1: liveness failure must restart the task (doc of Task.LivenessProbe).
func TestAuditLivenessRestarts(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{"a": {Sh: "echo s >> starts; exec sleep 60",
		LivenessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: freePort(t)}, PeriodSeconds: 1, FailureThreshold: 1}}}}
	r := run(t, 9*time.Second, 0, wf, nil, "a")
	if n := lines("starts"); n < 2 {
		t.Errorf("started %d time(s) in 9s; err=%v\n%s", n, r.err, r.log)
	}
}

// R2: one readiness blip below failureThreshold must not re-run the children.
func TestAuditReadinessBlip(t *testing.T) {
	t.Chdir(t.TempDir())
	port := freePort(t)
	var n atomic.Int32
	srv := &http.Server{Addr: fmt.Sprintf("localhost:%d", port), Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) == 3 {
			w.WriteHeader(503)
		}
	})}
	go srv.ListenAndServe()
	defer srv.Close()
	wf := &types.Workflow{Tasks: types.Tasks{
		"a": {Sh: "exec sleep 60", ReadinessProbe: &types.Probe{HTTPGet: &types.HTTPGetAction{Port: port}, PeriodSeconds: 1, FailureThreshold: 5}},
		"b": {Sh: "echo s >> starts; exec sleep 60", Type: types.TaskTypeService, Dependencies: types.Strings{"a"}}}}
	r := run(t, 8*time.Second, 0, wf, nil, "b")
	if c := lines("starts"); c != 1 {
		t.Errorf("child started %d times\n%s", c, r.log)
	}
}

// R3: Ctrl-C while waiting for a semaphore is not a task failure.
func TestAuditSemaphoreShutdown(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Semaphores: map[string]int{"s": 1}, Tasks: types.Tasks{
		"a": {Sh: "exec sleep 60", Semaphore: "s"}, "b": {Sh: "exec sleep 60", Semaphore: "s"}}}
	r := run(t, time.Second, 0, wf, nil, "a", "b")
	if r.err != nil {
		t.Errorf("interrupt reported as failure: %v", r.err)
	}
}

// R4: a source change followed by a target write within 100ms must re-run the task.
func TestAuditWatchTargetMasksSource(t *testing.T) {
	for _, writeTarget := range []bool{false, true} {
		t.Chdir(t.TempDir())
		_ = os.Mkdir("w", 0o755)
		_ = os.WriteFile("w/src", []byte("1"), 0o644)
		wf := &types.Workflow{Tasks: types.Tasks{"a": {Type: types.TaskTypeService, Sh: "echo s >> starts; exec sleep 60",
			Watch: types.Strings{"w"}, Targets: types.Strings{"w/out"}}}}
		r := run(t, 3*time.Second, 0, wf, func() {
			time.Sleep(time.Second)
			_ = os.WriteFile("w/src", []byte("2"), 0o644)
			time.Sleep(30 * time.Millisecond)
			if writeTarget {
				_ = os.WriteFile("w/out", []byte("2"), 0o644)
			}
		}, "a")
		if strings.Count(r.log, "re-running") == 0 {
			t.Errorf("target written=%v: src change lost, starts=%d", writeTarget, lines("starts"))
		}
	}
}

// R11: a portless service with an explicit readiness probe is not ready before the probe passes.
func TestAuditPortlessReadiness(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"a": {Sh: "exec sleep 60", ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: freePort(t)}, PeriodSeconds: 1}},
		"b": {Sh: "echo s >> starts", Dependencies: types.Strings{"a"}}}}
	run(t, 2*time.Second, 0, wf, nil, "b")
	if lines("starts") > 0 {
		t.Errorf("b started although a's readiness probe never passed")
	}
}

// R12: R8 with more time: are the children only late, or can they stay blocked?
func TestAuditAlwaysJobChildrenLate(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"a": {Sh: "echo a >> as; sleep 0.5", RestartPolicy: "Always"},
		"b": {Sh: "echo s >> starts", Dependencies: types.Strings{"a"}}}}
	r := run(t, 12*time.Second, 0, wf, nil, "b")
	t.Logf("a ran %d times, b ran %d times, took %v, blocked msgs %d", lines("as"), lines("starts"), r.took, strings.Count(r.log, "is blocked by"))
}

// R13: no process of a task may outlive kit.
func TestAuditOrphan(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{"a": {Sh: "(trap '' TERM; exec sleep 8) >/dev/null 2>&1 & echo $! > pid; wait"}}}
	run(t, time.Second, 0, wf, nil, "a")
	b, _ := os.ReadFile("pid")
	st, err := os.ReadFile("/proc/" + strings.TrimSpace(string(b)) + "/stat")
	if err == nil && !strings.Contains(string(st), ") Z ") {
		t.Errorf("RunSubgraph returned while child is alive: %.40s", st)
	}
}

// S2: UI port in use.
func TestAuditServerPortInUse(t *testing.T) {
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	StartServer(ctx, l.Addr().(*net.TCPAddr).Port, &sync.WaitGroup{}, NewDAG[*TaskNode]("x"), make(chan *TaskNode))
}

// R5: Skip with a watched directory.
func TestAuditSkipDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	_ = os.Mkdir("src", 0o755)
	_ = os.WriteFile("src/f", []byte("1"), 0o644)
	_ = os.WriteFile("out", []byte("1"), 0o644)
	now := time.Now()
	_ = os.Chtimes("src", now.Add(-3*time.Hour), now.Add(-3*time.Hour))
	_ = os.Chtimes("out", now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	_ = os.Chtimes("src/f", now.Add(-time.Hour), now.Add(-time.Hour))
	for _, w := range []string{"src/f", "src"} {
		if (&types.Task{Watch: types.Strings{w}, Targets: types.Strings{"out"}}).Skip() {
			t.Errorf("watch: %s: task skipped although src/f is newer than out", w)
		}
	}
}

// R6: documented lower-case type.
func TestAuditLowercaseType(t *testing.T) {
	var task types.Task
	if err := json.Unmarshal([]byte(`{"type":"service","sh":"sleep 1"}`), &task); err != nil {
		return
	}
	if err := task.Validate(); err == nil && task.GetType() != types.TaskTypeService {
		t.Errorf(`type "service" accepted but treated as non-service, restart policy %s`, task.GetRestartPolicy())
	}
}

// R7: the stall clock must start with the task, not with kit.
func TestAuditStallClock(t *testing.T) {
	t.Chdir(t.TempDir())
	d := &metav1.Duration{Duration: 2 * time.Second}
	wf := &types.Workflow{Tasks: types.Tasks{
		"early": {Sh: "sleep 1.5"},
		"b":     {Sh: "sleep 1", Dependencies: types.Strings{"early"}, StalledTimeout: d},
		"late":  {Sh: "sleep 2.5"},
		"c":     {Sh: "sleep 4", Dependencies: types.Strings{"late"}, StalledTimeout: d}}}
	r := run(t, 12*time.Second, 0, wf, nil, "b", "c")
	if strings.Contains(r.log, "[b] no output for") {
		t.Errorf("b ran 1s but was marked stalled at 2s")
	}
	if !strings.Contains(r.log, "[c] no output for") {
		t.Errorf("c was silent for 4s with a 2s timeout and was never marked stalled")
	}
}

// R8: job with restartPolicy Always must still start its children.
func TestAuditAlwaysJobChildren(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"a": {Sh: "sleep 0.5", RestartPolicy: "Always"},
		"b": {Sh: "echo s >> starts", Dependencies: types.Strings{"a"}}}}
	r := run(t, 2500*time.Millisecond, 0, wf, nil, "b")
	if lines("starts") == 0 {
		t.Errorf("a succeeded at 0.5s, b not started by 2.5s\n%s", r.log)
	}
}

// R9: service with restartPolicy Never/OnFailure must keep running.
func TestAuditServiceOnFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{"a": {Type: types.TaskTypeService, RestartPolicy: "OnFailure", Sh: "exec sleep 60"}}}
	r := run(t, 5*time.Second, 0, wf, nil, "a")
	if r.ctx == nil {
		t.Errorf("kit exited by itself after %v and killed the running service\n%s", r.took, r.log)
	}
}

// R10: a service that stalls while starting must still block its dependents.
func TestAuditStalledStartingBlocks(t *testing.T) {
	t.Chdir(t.TempDir())
	p := freePort(t)
	wf := &types.Workflow{Tasks: types.Tasks{
		"db":  {Sh: "exec sleep 60", Ports: types.Ports{{ContainerPort: p}}, StalledTimeout: &metav1.Duration{Duration: time.Second}},
		"mig": {Sh: "sleep 2"},
		"app": {Sh: "echo s >> starts", Dependencies: types.Strings{"db", "mig"}}}}
	r := run(t, 4*time.Second, 0, wf, nil, "app")
	if lines("starts") > 0 {
		t.Errorf("app started although db never became ready\n%s", r.log)
	}
}
