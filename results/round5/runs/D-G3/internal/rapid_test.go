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
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"pgregory.net/rapid"
)

type sbuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *sbuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *sbuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type run struct {
	log    *sbuf
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

func grace(n int32) *int32 { return &n }

func start(wf *types.Workflow, names, skip []string) *run {
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{log: &sbuf{}, cancel: cancel, done: make(chan struct{})}
	if wf.TerminationGracePeriodSeconds == nil {
		wf.TerminationGracePeriodSeconds = grace(1)
	}
	go func() {
		r.err = RunSubgraph(ctx, cancel, 0, false, log.New(r.log, "", log.Lmicroseconds), wf, names, skip)
		close(r.done)
	}()
	return r
}

// wait tells if the run ended by itself in d. If not, it stops the run.
func (r *run) wait(d time.Duration) bool {
	select {
	case <-r.done:
		return true
	case <-time.After(d):
		r.cancel()
		<-r.done
		return false
	}
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

func tmp(t *testing.T) string { d := t.TempDir(); t.Chdir(d); return d }

func until(d time.Duration, f func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if f() {
			return true
		}
	}
	return f()
}

// Random acyclic workflow of jobs. Model: each requested job and ancestor
// runs once, after all its parents ended; the result is an error iff a job failed.
func TestRapidWorkflow(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		dir := filepath.Join(root, fmt.Sprint(iter.Add(1)))
		_ = os.MkdirAll(dir, 0o755)
		trace := filepath.Join(dir, "trace")
		n := rapid.IntRange(1, 5).Draw(t, "n")
		tasks := types.Tasks{"hook": {Sh: "sleep 0.05"}}
		var skip []string
		fail := map[string]bool{}
		var names []string
		for i := range n {
			name := fmt.Sprint("t", i)
			names = append(names, name)
			var deps types.Strings
			for j := range i {
				if rapid.Bool().Draw(t, fmt.Sprintf("dep%d_%d", i, j)) {
					deps = append(deps, fmt.Sprint("t", j))
				}
			}
			k := types.Task{Dependencies: deps}
			code := 0
			switch rapid.SampledFrom([]string{"ok", "ok", "ok", "slow", "fail", "skip", "hook", "mutex", "sema"}).Draw(t, name) {
			case "slow":
				k.Sh = "sleep 0.03;"
			case "fail":
				code = 1
				fail[name] = true
			case "skip":
				skip = append(skip, name)
			case "hook":
				k.Lifecycle = &types.Lifecycle{OnSuccess: "hook"}
			case "mutex":
				k.Mutex = "m"
			case "sema":
				k.Semaphore = "s"
			}
			k.Sh = fmt.Sprintf("echo '+%s' >> %s; %s echo '-%s' >> %s; exit %d", name, trace, k.Sh, name, trace, code)
			tasks[name] = k
		}
		wf := &types.Workflow{Tasks: tasks, Semaphores: map[string]int{"s": 1}}
		r := start(wf, names, skip)
		if !r.wait(10 * time.Second) {
			t.Fatalf("did not end in 10s\n%s", r.log)
		}
		if r.err != nil && len(fail) == 0 {
			t.Fatalf("error %v without a failing task", r.err)
		}
		if r.err == nil && len(fail) > 0 {
			t.Fatalf("no error, but %v fail", fail)
		}
		started, ended := map[string]int{}, map[string]bool{}
		sk := map[string]bool{}
		for _, s := range skip {
			sk[s] = true
		}
		for _, l := range strings.Fields(read(trace)) {
			if l[0] == '-' {
				ended[l[1:]] = true
				continue
			}
			started[l[1:]]++
			for _, d := range tasks[l[1:]].Dependencies {
				if !ended[d] && !sk[d] {
					t.Fatalf("%s started before %s ended", l[1:], d)
				}
			}
		}
		for _, x := range names {
			if started[x] > 1 {
				t.Fatalf("%s ran %d times: %q\n%s", x, started[x], read(trace), r.log)
			}
			if len(fail) == 0 && !sk[x] && started[x] != 1 {
				t.Fatalf("%s ran %d times", x, started[x])
			}
		}
	})
}

// Diamond a,b -> c. b has a slow onSuccess hook. c must run once.
func TestRapidDiamondHook(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		trace := filepath.Join(root, fmt.Sprint("d", iter.Add(1)))
		a := rapid.SampledFrom([]int{0, 100, 200, 400}).Draw(t, "aMs")
		h := rapid.SampledFrom([]int{0, 300, 600}).Draw(t, "hookMs")
		sl := func(ms int) string { return fmt.Sprintf("sleep %.2f;", float64(ms)/1000) }
		wf := &types.Workflow{Tasks: types.Tasks{
			"h": {Sh: sl(h)},
			"a": {Sh: sl(a)},
			"b": {Sh: "true", Lifecycle: &types.Lifecycle{OnSuccess: "h"}},
			"c": {Sh: "echo start >> " + trace + "; sleep 0.8; echo end >> " + trace, Dependencies: types.Strings{"a", "b"}},
		}}
		r := start(wf, []string{"c"}, nil)
		if !r.wait(8 * time.Second) {
			t.Fatalf("no end\n%s", r.log)
		}
		if got := read(trace); got != "start\nend\n" {
			t.Fatalf("c trace %q\n%s", got, r.log)
		}
	})
}

// A command that ends with exit 0 succeeds for each documented log value.
func TestRapidLogTarget(t *testing.T) {
	tmp(t)
	rapid.Check(t, func(t *rapid.T) {
		l := rapid.SampledFrom([]string{"", "x.log", "/dev/null"}).Draw(t, "log")
		sh := rapid.SampledFrom([]string{"true", "echo hi", "echo hi; sleep 0.05; echo ho"}).Draw(t, "sh")
		r := start(&types.Workflow{Tasks: types.Tasks{"a": {Sh: sh, Log: l}}}, []string{"a"}, nil)
		if !r.wait(5*time.Second) || r.err != nil {
			t.Fatalf("log=%q sh=%q: err=%v\n%s", l, sh, r.err, r.log)
		}
	})
}

// All output is logged, whatever its chunks and its last byte are.
func TestRapidLogWriter(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		chunks := rapid.SliceOf(rapid.StringMatching(`[ab\n]{0,4}`)).Draw(t, "chunks")
		var b bytes.Buffer
		w := &logWriter{logger: log.New(&b, "", 0), prefixSuffixProvider: func() (string, string) { return "", "" }}
		for _, c := range chunks {
			_, _ = w.Write([]byte(c))
		}
		s := strings.Join(chunks, "")
		if strings.TrimSuffix(b.String(), "\n") != strings.TrimSuffix(s, "\n") {
			t.Fatalf("wrote %q, logged %q", s, b.String())
		}
	})
}

func TestRapidDAG(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 7).Draw(t, "n")
		d := NewDAG[bool]("x")
		reach := make([][]bool, n)
		for i := range n {
			d.AddNode(fmt.Sprint(i), true)
			reach[i] = make([]bool, n)
		}
		for range rapid.IntRange(0, 12).Draw(t, "m") {
			a, b := rapid.IntRange(0, n-1).Draw(t, "a"), rapid.IntRange(0, n-1).Draw(t, "b")
			d.AddEdge(fmt.Sprint(a), fmt.Sprint(b))
			reach[a][b] = true
		}
		for k := range n {
			for i := range n {
				for j := range n {
					reach[i][j] = reach[i][j] || reach[i][k] && reach[k][j]
				}
			}
		}
		cyc := false
		for i := range n {
			cyc = cyc || reach[i][i]
		}
		c := d.findCycle()
		if (c != nil) != cyc {
			t.Fatalf("cycle %v want %v", c, cyc)
		}
		q := rapid.IntRange(0, n-1).Draw(t, "q")
		got := d.Subgraph([]string{fmt.Sprint(q)})
		for i := range n {
			if want := i == q || reach[i][q]; got[fmt.Sprint(i)] != want {
				t.Fatalf("subgraph(%d) has %d = %v", q, i, !want)
			}
		}
	})
}

func genGens(t *rapid.T) map[string]int {
	return map[string]int{"a": rapid.IntRange(0, 3).Draw(t, "a"), "b": rapid.IntRange(0, 3).Draw(t, "b")}
}

func TestRapidDispatches(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		d := dispatches{}
		g1, g2 := genGens(t), genGens(t)
		if !d.fresh("c", g1) {
			t.Fatal("first run not fresh")
		}
		d.record("c", g1)
		if want := g2["a"] > g1["a"] || g2["b"] > g1["b"]; d.fresh("c", g2) != want {
			t.Fatalf("%v %v", g1, g2)
		}
	})
}

// Events in a random order against the status methods: stall/unstall is identity.
func TestRapidStall(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := rapid.SampledFrom([]string{"pending", "waiting", "starting", "running", "succeeded", "failed", "cancelled", "skipped"}).Draw(t, "p")
		n := &TaskNode{Phase: p}
		n.markStalled(time.Second)
		n.unstall()
		if n.getPhase() != p {
			t.Fatalf("%s -> %s", p, n.getPhase())
		}
	})
}

// A run that gives no output for the timeout is stalled, whenever it started.
func TestRapidStalledTimer(t *testing.T) {
	tmp(t)
	rapid.Check(t, func(t *rapid.T) {
		dep := rapid.SampledFrom([]int{0, 200, 450, 700}).Draw(t, "depMs")
		to := 500 * time.Millisecond
		wf := &types.Workflow{Tasks: types.Tasks{
			"dep": {Sh: fmt.Sprintf("sleep %.2f", float64(dep)/1000)},
			"a":   {Sh: "sleep 1.2", Dependencies: types.Strings{"dep"}, StalledTimeout: &metav1.Duration{Duration: to}},
		}}
		r := start(wf, []string{"a"}, nil)
		var began, stalled time.Time
		go func() {
			until(4*time.Second, func() bool {
				l := r.log.String()
				if began.IsZero() && strings.Contains(l, "[a] (running)") {
					began = time.Now()
				}
				if stalled.IsZero() && strings.Contains(l, "[a] no output") {
					stalled = time.Now()
				}
				return false
			})
		}()
		r.wait(6 * time.Second)
		l := r.log.String()
		if !strings.Contains(l, "[a] no output") {
			t.Fatalf("dep=%dms: silent 1.2s run with timeout %s never stalled", dep, to)
		}
		if d := stalled.Sub(began); d < to-100*time.Millisecond {
			t.Fatalf("dep=%dms: stalled %s after the start, timeout %s", dep, d, to)
		}
	})
}

// The probe calls back "ready" once for one uninterrupted service, however
// the results (below the failure threshold) flap.
func TestRapidProbeFlap(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		res := rapid.SliceOfN(rapid.Bool(), 1, 3).Draw(t, "results")
		var i atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if n := int(i.Add(1)) - 1; n < len(res) && !res[n] {
				w.WriteHeader(500)
			}
		}))
		defer srv.Close()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var ok, bad atomic.Int64
		// a negative period removes the delay
		p := types.Probe{HTTPGet: &types.HTTPGetAction{Port: uint16(srv.Listener.Addr().(*net.TCPAddr).Port)}, PeriodSeconds: -1, FailureThreshold: 20}
		go probeLoop(ctx, p, func(o bool, _ error) {
			if o {
				ok.Add(1)
			} else {
				bad.Add(1)
			}
		})
		until(2*time.Second, func() bool { return int(i.Load()) > len(res)+2 })
		if ok.Load() != 1 || bad.Load() != 0 {
			t.Fatalf("results %v: %d ready callbacks", res, ok.Load())
		}
	})
}

func TestRapidProbeFDs(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		l, _ := net.Listen("tcp", "localhost:0")
		defer l.Close()
		var open, total atomic.Int64
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				open.Add(1)
				total.Add(1)
				go func() { _, _ = io.Copy(io.Discard, c); open.Add(-1); c.Close() }()
			}
		}()
		n := rapid.Int64Range(3, 20).Draw(t, "probes")
		ctx, cancel := context.WithCancel(context.Background())
		p := types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, PeriodSeconds: -1}
		go probeLoop(ctx, p, func(bool, error) {})
		until(2*time.Second, func() bool { return total.Load() >= n })
		cancel()
		time.Sleep(100 * time.Millisecond)
		if open.Load() > 1 {
			t.Fatalf("%d of %d probe connections still open after the probe ended", open.Load(), total.Load())
		}
	})
}

// A service whose probe fails is restarted (policy Always, documented in types.Probe).
func TestRapidProbeRestart(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		trace := filepath.Join(root, fmt.Sprint("p", iter.Add(1)))
		live := os.Getenv("LIVE") != "" || rapid.Bool().Draw(t, "liveness")
		p := &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 1}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1}
		k := types.Task{Sh: "echo s >> " + trace + "; exec sleep 30"}
		if live {
			k.LivenessProbe = p
		} else {
			k.ReadinessProbe = p
		}
		r := start(&types.Workflow{Tasks: types.Tasks{"a": k}}, []string{"a"}, nil)
		again := until(7*time.Second, func() bool { return strings.Count(read(trace), "s") > 1 })
		r.wait(0)
		if !again {
			t.Fatalf("service started once, not restarted 6s after the probe failed; result %v\n%s", r.err, r.log)
		}
	})
}

// kit's /events gives every node of the graph to a new client.
func TestRapidEventsStream(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.SampledFrom([]int{1, 50, 99, 100, 101, 120}).Draw(t, "nodes")
		d := NewDAG[*TaskNode]("x")
		for i := range n {
			d.AddNode(fmt.Sprint(i), &TaskNode{Name: fmt.Sprint(i), Phase: "pending", cancel: func() {}, mu: &sync.Mutex{}})
		}
		l, _ := net.Listen("tcp", "localhost:0")
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ev := make(chan *TaskNode)
		defer close(ev)
		go StartServer(ctx, port, &sync.WaitGroup{}, d, ev)
		var resp *http.Response
		until(2*time.Second, func() bool {
			c := http.Client{Timeout: 700 * time.Millisecond}
			var err error
			resp, err = c.Get(fmt.Sprintf("http://localhost:%d/events", port))
			return err == nil
		})
		got := 0
		if resp != nil {
			sc := bufio.NewScanner(resp.Body)
			for sc.Scan() {
				if strings.HasPrefix(sc.Text(), "data:") {
					if got++; got == n {
						break
					}
				}
			}
			resp.Body.Close()
		}
		if got != n {
			t.Fatalf("%d nodes, client got %d", n, got)
		}
	})
}

// Stop at a random time: no failure is reported when no task fails.
func TestRapidInterrupt(t *testing.T) {
	tmp(t)
	rapid.Check(t, func(t *rapid.T) {
		tasks := types.Tasks{}
		var names []string
		for i := range rapid.IntRange(1, 3).Draw(t, "n") {
			k := types.Task{Sh: "exec sleep 5"}
			switch rapid.SampledFrom([]string{"plain", "mutex", "sema"}).Draw(t, "k") {
			case "mutex":
				k.Mutex = "mi"
			case "sema":
				k.Semaphore = "s"
			}
			names = append(names, fmt.Sprint("t", i))
			tasks[names[i]] = k
		}
		r := start(&types.Workflow{Tasks: tasks, Semaphores: map[string]int{"s": 1}}, names, nil)
		time.Sleep(time.Duration(rapid.SampledFrom([]int{0, 5, 100}).Draw(t, "ms")) * time.Millisecond)
		r.cancel()
		select {
		case <-r.done:
		case <-time.After(8 * time.Second):
			t.Fatal("shutdown hangs")
		}
		if r.err != nil {
			t.Fatalf("interrupt reported as %v\n%s", r.err, r.log)
		}
	})
}

// Changes of a watched source: the last run started after the last change.
// The task may also write its target (never the source).
func TestRapidWatch(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		dir := filepath.Join(root, fmt.Sprint("w", iter.Add(1)))
		_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
		src := filepath.Join(dir, "src", "f")
		_ = os.WriteFile(src, []byte("0"), 0o644)
		watch := rapid.SampledFrom([]string{"src", "src/f"}).Draw(t, "watch")
		wf := &types.Workflow{Tasks: types.Tasks{"a": {
			WorkingDir: dir, Watch: types.Strings{watch}, Targets: types.Strings{"src/out"}, Type: types.TaskTypeService,
			Sh: "cat src/f > seen; exec sleep 60"}}}
		r := start(wf, []string{"a"}, nil)
		defer r.wait(0)
		seen := func() string { return read(filepath.Join(dir, "seen")) }
		if !until(3*time.Second, func() bool { return seen() == "0" }) {
			t.Fatal("no first run")
		}
		var ops []string
		n := rapid.IntRange(1, 3).Draw(t, "ops")
		for i := range n {
			op := rapid.SampledFrom([]string{"write", "write+target", "rename"}).Draw(t, "op")
			ops = append(ops, op)
			v := []byte(fmt.Sprint(i + 1))
			switch op {
			case "rename":
				_ = os.WriteFile(filepath.Join(dir, "x"), v, 0o644)
				_ = os.Rename(filepath.Join(dir, "x"), src)
			default:
				_ = os.WriteFile(src, v, 0o644)
				if op == "write+target" {
					time.Sleep(20 * time.Millisecond)
					_ = os.WriteFile(filepath.Join(dir, "src", "out"), v, 0o644)
				}
			}
			time.Sleep(time.Duration(rapid.SampledFrom([]int{0, 150}).Draw(t, "gap")) * time.Millisecond)
		}
		if !until(1500*time.Millisecond, func() bool { return seen() == fmt.Sprint(n) }) {
			t.Fatalf("watch=%s ops=%v: last content %d, last run saw %q", watch, ops, n, seen())
		}
	})
}

// a (job) -> b (service with a port that is not open yet). When a runs again,
// b must end on a's newest output, whatever phase b is in.
func TestRapidParentRerun(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		dir := filepath.Join(root, fmt.Sprint("r", iter.Add(1)))
		_ = os.MkdirAll(dir, 0o755)
		src := filepath.Join(dir, "src")
		_ = os.WriteFile(src, []byte("0"), 0o644)
		ports := rapid.Bool().Draw(t, "bHasPort")
		b := types.Task{WorkingDir: dir, Dependencies: types.Strings{"a"}, Type: types.TaskTypeService, Sh: "cat out > seen; exec sleep 60"}
		if ports {
			b.Ports = types.Ports{{ContainerPort: 1}} // never ready: b stays "starting"
		}
		r := start(&types.Workflow{Tasks: types.Tasks{
			"a": {WorkingDir: dir, Watch: types.Strings{"src"}, Sh: "cp src out"}, "b": b}}, []string{"b"}, nil)
		defer r.wait(0)
		seen := func() string { return read(filepath.Join(dir, "seen")) }
		if !until(3*time.Second, func() bool { return seen() == "0" }) {
			t.Fatal("no first run")
		}
		_ = os.WriteFile(src, []byte("1"), 0o644)
		if !until(1500*time.Millisecond, func() bool { return seen() == "1" }) {
			t.Fatalf("bHasPort=%v: a ran again (out=%q) but b still uses %q\n%s", ports, read(filepath.Join(dir, "out")), seen(), r.log)
		}
	})
}

// Type and restart policy of a requested long-running service: kit keeps it up.
func TestRapidServiceStaysUp(t *testing.T) {
	tmp(t)
	rapid.Check(t, func(t *rapid.T) {
		pol := rapid.SampledFrom([]string{"", "Always", "OnFailure", "Never"}).Draw(t, "policy")
		r := start(&types.Workflow{Tasks: types.Tasks{"a": {Type: types.TaskTypeService, Sh: "exec sleep 60", RestartPolicy: pol}}}, []string{"a"}, nil)
		if r.wait(700 * time.Millisecond) {
			t.Fatalf("policy %q: kit stopped the service and ended with %v\n%s", pol, r.err, r.log)
		}
	})
}

// a (service type as documented) -> b: b starts.
func TestRapidTypeSpelling(t *testing.T) {
	tmp(t)
	rapid.Check(t, func(t *rapid.T) {
		ty := rapid.SampledFrom([]types.TaskType{"Service", "service"}).Draw(t, "type")
		r := start(&types.Workflow{Tasks: types.Tasks{"a": {Type: ty, Sh: "exec sleep 60"}, "b": {Sh: "true", Dependencies: types.Strings{"a"}}}}, []string{"b"}, nil)
		if !r.wait(1500*time.Millisecond) || r.err != nil {
			t.Fatalf("type %q: b did not run; %v\n%s", ty, r.err, r.log)
		}
	})
}

// A job runs or the config is refused, for each seat count.
func TestRapidSeats(t *testing.T) {
	tmp(t)
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(-1, 3).Draw(t, "seats")
		r := start(&types.Workflow{Semaphores: map[string]int{"s": n}, Tasks: types.Tasks{"a": {Sh: "true", Semaphore: "s"}}}, []string{"a"}, nil)
		if !r.wait(time.Second) {
			t.Fatalf("seats=%d: job never starts", n)
		}
	})
}

// A job's children start when the job succeeds, for each restart policy.
func TestRapidAlwaysJobChild(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		f := filepath.Join(root, fmt.Sprint("c", iter.Add(1)))
		pol := rapid.SampledFrom([]string{"Never", "OnFailure", "Always"}).Draw(t, "policy")
		dur := rapid.SampledFrom([]string{"0", "0.3"}).Draw(t, "dur")
		r := start(&types.Workflow{Tasks: types.Tasks{"a": {Sh: "sleep " + dur, RestartPolicy: pol}, "b": {Sh: "echo x > " + f, Dependencies: types.Strings{"a"}}}}, []string{"b"}, nil)
		t0 := time.Now()
		ok := until(8*time.Second, func() bool { return read(f) != "" })
		d := time.Since(t0)
		r.wait(0)
		if !ok || d > 2*time.Second {
			t.Fatalf("a policy=%s dur=%s: b started=%v after %s\n%s", pol, dur, ok, d, r.log)
		}
	})
}

func TestRapidTitle(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ps := rapid.SliceOfN(rapid.SampledFrom([]string{"pending", "running", "succeeded", "skipped", "failed", "cancelled"}), 1, 4).Draw(t, "p")
		m := map[string]*TaskNode{}
		done := true
		for i, p := range ps {
			m[fmt.Sprint(i)] = &TaskNode{Name: fmt.Sprint(i), Phase: p}
			done = done && (p == "succeeded" || p == "skipped")
		}
		s := workflowTitle("w", m)
		if strings.HasSuffix(s, "done") != done {
			sort.Strings(ps)
			t.Fatalf("%v: %q", ps, s)
		}
	})
}
