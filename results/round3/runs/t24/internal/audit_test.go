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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type safeBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *safeBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type result struct {
	err      error
	timedOut bool // kit did not stop by itself
	stuck    bool // kit did not return 8s after cancel
	log      string
	took     time.Duration
}

func ptr[T any](x T) *T { return &x }

func run(t *testing.T, wf *types.Workflow, limit time.Duration, names, skip []string, during func()) result {
	t.Helper()
	if wf.TerminationGracePeriodSeconds == nil {
		wf.TerminationGracePeriodSeconds = ptr(int32(0))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &safeBuf{}
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- RunSubgraph(ctx, cancel, 0, false, log.New(out, "", log.Lmicroseconds), wf, names, skip) }()
	if during != nil {
		go during()
	}
	r := result{}
	select {
	case r.err = <-done:
	case <-time.After(limit):
		r.timedOut = true
		cancel()
		select {
		case r.err = <-done:
		case <-time.After(8 * time.Second):
			r.stuck = true
		}
	}
	r.took = time.Since(start)
	r.log = out.String()
	t.Logf("err=%v timedOut=%v stuck=%v took=%s\n%s", r.err, r.timedOut, r.stuck, r.took, r.log)
	return r
}

func lines(p string) int { b, _ := os.ReadFile(p); return bytes.Count(b, []byte("\n")) }

func freePort(t *testing.T) uint16 {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return uint16(l.Addr().(*net.TCPAddr).Port)
}

func TestAudit_LivenessFailure(t *testing.T) {
	for _, policy := range []string{"Always", "Never"} {
		t.Run(policy, func(t *testing.T) {
			t.Chdir(t.TempDir())
			wf := &types.Workflow{TerminationGracePeriodSeconds: ptr(int32(1)), Tasks: types.Tasks{"svc": {
				Type: "Service", Sh: "echo x >> starts; exec sleep 60", RestartPolicy: policy,
				LivenessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: freePort(t)}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1},
				Lifecycle:     &types.Lifecycle{OnFailure: "hook"},
			}, "hook": {Sh: "touch hooked"}, "keep": {Sh: "sleep 60"}}}
			r := run(t, wf, 9*time.Second, []string{"svc", "keep"}, nil, nil)
			_, e := os.Stat("hooked")
			t.Logf("starts=%d hook ran=%v", lines("starts"), e == nil)
			if policy == "Always" && lines("starts") < 2 {
				t.Error("not restarted after liveness failure")
			}
			if policy == "Never" && r.err == nil {
				t.Error("RunSubgraph returned nil after liveness failure")
			}
		})
	}
}

func TestAudit_ReadinessWithoutPorts(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc":   {Sh: "exec sleep 60", ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: freePort(t)}, InitialDelaySeconds: 1, PeriodSeconds: 1}},
		"child": {Sh: "touch child", Dependencies: types.Strings{"svc"}},
	}}
	run(t, wf, 3*time.Second, []string{"child"}, nil, nil)
	if _, err := os.Stat("child"); err == nil {
		t.Error("child ran though svc never became ready")
	}
}

func TestAudit_StalledWhileStartingUnblocks(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc":   {Sh: "exec sleep 60", Ports: types.Ports{{ContainerPort: freePort(t)}}, StalledTimeout: &metav1.Duration{Duration: 200 * time.Millisecond}},
		"job":   {Sh: "sleep 1"},
		"child": {Sh: "touch child", Dependencies: types.Strings{"svc", "job"}},
	}}
	r := run(t, wf, 3*time.Second, []string{"child", "svc"}, nil, nil)
	if _, err := os.Stat("child"); err == nil {
		t.Error("child ran though svc never became ready")
	}
	if strings.Contains(r.log, "all requested tasks are running") {
		t.Error("reported all running")
	}
}

func TestAudit_BackgroundChildBlocksShutdown(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{"a": {Sh: "sleep 14 & echo started"}}}
	r := run(t, wf, time.Second, []string{"a"}, nil, nil)
	if r.stuck {
		t.Error("did not stop within 8s of cancel with zero grace period")
	}
}

func TestAudit_BackgroundChildControl(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{"a": {Sh: "sleep 14 & echo started; wait"}}}
	if r := run(t, wf, time.Second, []string{"a"}, nil, nil); r.stuck {
		t.Error("stuck")
	}
}

func TestAudit_HookOutputAfterLogClosed(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"a":    {Sh: "echo hi", Lifecycle: &types.Lifecycle{OnSuccess: "hook"}},
		"hook": {Sh: "sleep 0.3; echo one; sleep 0.3; echo two; sleep 0.3; touch hookdone"},
	}}
	run(t, wf, 5*time.Second, []string{"a"}, nil, nil)
	if _, err := os.Stat("hookdone"); err != nil {
		t.Error("hook did not complete")
	}
}

func TestAudit_SemaphoreCancel(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("src", nil, 0o644)
	wf := &types.Workflow{Semaphores: map[string]int{"s": 1}, Tasks: types.Tasks{
		"holder": {Sh: "sleep 3", Semaphore: "s"},
		"gate":   {Sh: "sleep 0.5"},
		"b":      {Sh: "touch b", Semaphore: "s", Watch: types.Strings{"src"}, Dependencies: types.Strings{"gate"}},
	}}
	r := run(t, wf, 8*time.Second, []string{"holder", "b"}, nil, func() {
		time.Sleep(1200 * time.Millisecond)
		os.WriteFile("src", []byte("x"), 0o644)
	})
	if r.took < 3*time.Second {
		t.Error("workflow terminated because a waiting task was re-triggered")
	}
}

func TestAudit_SemaphoreShutdown(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Semaphores: map[string]int{"s": 1}, Tasks: types.Tasks{
		"a": {Sh: "sleep 60", Semaphore: "s"}, "b": {Sh: "sleep 60", Semaphore: "s"},
	}}
	if r := run(t, wf, time.Second, []string{"a", "b"}, nil, nil); r.err != nil {
		t.Errorf("plain interrupt reported as %v", r.err)
	}
}

func TestAudit_DiamondDoubleRun(t *testing.T) {
	bad := 0
	for range 40 {
		func() {
			t.Chdir(t.TempDir())
			tasks := types.Tasks{}
			var deps types.Strings
			for i := range 12 {
				n := fmt.Sprintf("p%d", i)
				tasks[n] = types.Task{}
				deps = append(deps, n)
			}
			tasks["c"] = types.Task{Sh: "echo x >> runs; sleep 0.2", Dependencies: deps}
			wf := &types.Workflow{TerminationGracePeriodSeconds: ptr(int32(0)), Tasks: tasks}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			out := &safeBuf{}
			RunSubgraph(ctx, cancel, 0, false, log.New(out, "", 0), wf, []string{"c"}, nil)
			if n := strings.Count(out.String(), "job running"); lines("runs") > 1 {
				bad++
				if bad == 1 {
					t.Logf("%d job-running lines\n%s", n, out.String())
				}
			}
		}()
	}
	if bad > 0 {
		t.Errorf("child executed more than once in %d/40 runs", bad)
	}
}

func TestAudit_ServiceExitRerunsChild(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc":  {Type: "Service", Sh: "sleep 1", RestartPolicy: "Never"},
		"c":    {Sh: "echo x >> runs", Dependencies: types.Strings{"svc"}},
		"keep": {Sh: "sleep 2"},
	}}
	run(t, wf, 5*time.Second, []string{"c", "keep"}, nil, nil)
	if n := lines("runs"); n != 1 {
		t.Errorf("child ran %d times", n)
	}
}

func TestAudit_ServiceNeverExitsAtOnce(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{"svc": {Type: "Service", Sh: "sleep 2; touch finished", RestartPolicy: "Never"}}}
	run(t, wf, 5*time.Second, []string{"svc"}, nil, nil)
	if _, err := os.Stat("finished"); err != nil {
		t.Error("service was killed as soon as it was running")
	}
}

func TestAudit_SkippedServiceNeverExits(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{"svc": {Type: "Service", Sh: "sleep 60"}}}
	if r := run(t, wf, 2*time.Second, []string{"svc"}, []string{"svc"}, nil); r.timedOut {
		t.Error("kit never exits though its only task is skipped")
	}
}

func TestAudit_AlwaysJobDelaysChild(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"a": {Sh: "echo x >> aruns; sleep 0.2", RestartPolicy: "Always"},
		"c": {Sh: "date +%s.%N >> cruns", Dependencies: types.Strings{"a"}},
		"k": {Sh: "sleep 60"},
	}}
	run(t, wf, 11*time.Second, []string{"c", "k"}, nil, nil)
	t.Logf("a ran %d, c ran %d", lines("aruns"), lines("cruns"))
	if lines("cruns") < lines("aruns")-1 {
		t.Error("child starved")
	}
}

func TestAudit_AtomicRenameWatch(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("src", []byte("0"), 0o644)
	wf := &types.Workflow{Tasks: types.Tasks{
		"a": {Sh: "echo x >> runs", Watch: types.Strings{"src"}}, "k": {Sh: "sleep 60"}}}
	run(t, wf, 3*time.Second, []string{"a", "k"}, nil, func() {
		time.Sleep(600 * time.Millisecond)
		os.WriteFile("src.tmp", []byte("1"), 0o644)
		os.Rename("src.tmp", "src")
		time.Sleep(800 * time.Millisecond)
		os.WriteFile("src", []byte("2"), 0o644)
	})
	if n := lines("runs"); n != 3 {
		t.Errorf("want 3 runs (start, rename, write), got %d", n)
	}
}

func TestAudit_LowercaseType(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"slow":  {Type: "job", Sh: "sleep 2; touch slowdone"},
		"fast":  {Sh: "sleep 0.3"},
		"child": {Sh: "test -e slowdone || touch early", Dependencies: types.Strings{"slow", "fast"}},
	}}
	run(t, wf, 5*time.Second, []string{"child"}, nil, nil)
	if _, err := os.Stat("early"); err == nil {
		t.Error("child started before job dependency finished")
	}
}

func TestAudit_PortPrintedAsZero(t *testing.T) {
	t.Chdir(t.TempDir())
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	p := uint16(l.Addr().(*net.TCPAddr).Port)
	wf := &types.Workflow{Tasks: types.Tasks{"svc": {Sh: "sleep 60", Ports: types.Ports{{ContainerPort: p}},
		ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: p}, InitialDelaySeconds: 1}}}}
	if r := run(t, wf, 2*time.Second, []string{"svc"}, nil, nil); strings.Contains(r.log, "localhost:0") {
		t.Error("printed port 0")
	}
}

func TestAudit_RerunLostAtExit(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("src", nil, 0o644)
	wf := &types.Workflow{Tasks: types.Tasks{
		"a": {Sh: "sleep 1; echo x >> runs", Watch: types.Strings{"src"}}, "b": {Sh: "sleep 2"}}}
	run(t, wf, 6*time.Second, []string{"a", "b"}, nil, func() {
		time.Sleep(1500 * time.Millisecond)
		os.WriteFile("src", []byte("1"), 0o644)
	})
	if n := lines("runs"); n != 2 {
		t.Errorf("a's second run was killed at exit: completed runs=%d", n)
	}
}

func TestAudit_ProbeLeaksConnections(t *testing.T) {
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
			go func() { io.Copy(io.Discard, c); open.Add(-1) }()
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	go probeLoop(ctx, types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, PeriodSeconds: 1}, func(bool, error) {})
	time.Sleep(4500 * time.Millisecond)
	cancel()
	time.Sleep(1200 * time.Millisecond)
	if n := open.Load(); n > 0 {
		t.Errorf("%d probe connections still open after the probe ended", n)
	}
}

func TestAudit_HTTPProbeHang(t *testing.T) {
	rel := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-rel }))
	defer s.Close()
	defer close(rel)
	var called atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: uint16(s.Listener.Addr().(*net.TCPAddr).Port)}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1}, func(bool, error) { called.Store(true) })
		close(ended)
	}()
	time.Sleep(10 * time.Second)
	if !called.Load() {
		t.Error("hung server: no failure after 10s with period=1s failureThreshold=1")
	}
	cancel()
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Error("probe loop did not stop on cancel")
	}
}

func TestAudit_EmptyProbePanics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("panic: %v", r)
			}
		}()
		task := types.Task{Sh: "x", ReadinessProbe: &types.Probe{}}
		if err := task.Validate(); err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		probeLoop(ctx, *task.ReadinessProbe, func(bool, error) {})
	})
}

func startUI(t *testing.T, nodes map[string]*TaskNode) string {
	port := freePort(t)
	d := NewDAG[*TaskNode]("x")
	d.Nodes = nodes
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go StartServer(ctx, int(port), &sync.WaitGroup{}, d, make(chan *TaskNode))
	time.Sleep(300 * time.Millisecond)
	return fmt.Sprintf("http://localhost:%d", port)
}

func TestAudit_EventsOver100Nodes(t *testing.T) {
	for _, n := range []int{100, 101} {
		nodes := map[string]*TaskNode{}
		for i := range n {
			nodes[fmt.Sprint(i)] = &TaskNode{Name: fmt.Sprint(i)}
		}
		u := startUI(t, nodes)
		c := http.Client{Timeout: 2 * time.Second}
		resp, err := c.Get(u + "/events")
		if err != nil {
			t.Errorf("%d nodes: %v", n, err)
			continue
		}
		resp.Body.Close()
	}
}

func TestAudit_LogTail(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("l", []byte("first\nhel"), 0o644)
	u := startUI(t, map[string]*TaskNode{"a": {Name: "a", logFile: "l"}})
	go func() {
		time.Sleep(500 * time.Millisecond)
		f, _ := os.OpenFile("l", os.O_APPEND|os.O_WRONLY, 0)
		f.WriteString("lo\n")
		f.Close()
		time.Sleep(1500 * time.Millisecond)
		os.WriteFile("l", []byte("rerun\n"), 0o644) // as os.Create does on a re-run
	}()
	c := http.Client{Timeout: 5 * time.Second}
	resp, err := c.Get(u + "/logs/a")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	s := bufio.NewScanner(resp.Body)
	for s.Scan() {
		if s.Text() != "" {
			got = append(got, s.Text())
		}
	}
	t.Logf("%q", got)
	j := strings.Join(got, "|")
	if !strings.Contains(j, "data: hello") {
		t.Error("line split")
	}
	if !strings.Contains(j, "rerun") {
		t.Error("output after truncation never sent")
	}
}

func TestAudit_PortInUsePanics(t *testing.T) {
	if os.Getenv("AUDIT_CHILD") == "" {
		t.Skip("set AUDIT_CHILD=1; crashes the test process")
	}
	t.Chdir(t.TempDir())
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	RunSubgraph(ctx, cancel, l.Addr().(*net.TCPAddr).Port, false, log.Default(), &types.Workflow{Tasks: types.Tasks{"a": {Sh: "sleep 3"}}}, []string{"a"}, nil)
}

func TestAudit_EnvfileAcrossTasks(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile("e", []byte("X=1\nY=2\nZ=3\n"), 0o644)
	tasks := types.Tasks{}
	var names []string
	for i := range 16 {
		n := fmt.Sprintf("t%d", i)
		names = append(names, n)
		tasks[n] = types.Task{Sh: `test "$NAME" = ` + n + ` || echo "` + n + ` got $NAME" >> wrong`, Env: types.EnvVars{"NAME": n}}
	}
	for range 60 {
		wf := &types.Workflow{Envfile: types.Envfile{"e"}, TerminationGracePeriodSeconds: ptr(int32(0)), Tasks: tasks}
		ctx, cancel := context.WithCancel(context.Background())
		RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, names, nil)
		cancel()
	}
	if b, _ := os.ReadFile("wrong"); len(b) > 0 {
		t.Errorf("tasks started with another task's env:\n%s", b)
	}
}
