//go:build checkwhitebox

// White-box checks of unexported parts. check.sh builds them on their own: a
// harmless rename can stop them from compiling, and that is not a violation.
package internal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kitproj/kit/internal/types"
	"github.com/kitproj/kit/internal/util"
	"github.com/kitproj/kit/internal/verified/envvar"
	"github.com/kitproj/kit/internal/verified/hook"
	"github.com/kitproj/kit/internal/verified/phase"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type probeCall struct {
	at time.Duration
	ok bool
}

// runProbe runs probeLoop in fake time. script gives one result per probe:
// '1' good, '0' refused, 's' status 500, 'r' status 300. It then cancels.
func runProbe(t *testing.T, p types.Probe, script string) (calls []probeCall, times []time.Duration) {
	synctest.Test(t, func(t *testing.T) {
		old := http.DefaultTransport
		defer func() { http.DefaultTransport = old }()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		var mu sync.Mutex
		http.DefaultTransport = fakeTransport(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			i := len(times)
			times = append(times, time.Since(start))
			if i == len(script)-1 {
				cancel()
			}
			if i >= len(script) {
				t.Error("probe after cancel")
				return nil, errors.New("late")
			}
			code := map[byte]int{'1': 200, 's': 500, 'r': 300}[script[i]]
			if code == 0 {
				return nil, errors.New("refused")
			}
			return &http.Response{StatusCode: code, Status: http.StatusText(code), Body: io.NopCloser(strings.NewReader("x")), Header: http.Header{}, Request: r}, nil
		})
		done := make(chan struct{})
		go func() {
			defer close(done)
			probeLoop(ctx, p, func(ok bool, err error) {
				if ok != (err == nil) {
					t.Errorf("callback(%v, %v)", ok, err)
				}
				mu.Lock()
				defer mu.Unlock()
				calls = append(calls, probeCall{time.Since(start), ok})
			})
		}()
		select {
		case <-done:
		case <-time.After(time.Hour):
			t.Error("probeLoop does not stop after cancel")
		}
	})
	return
}

func TestProbeLoop(t *testing.T) {
	get := &types.HTTPGetAction{Port: 1}
	s := time.Second
	for _, c := range []struct {
		name   string
		p      types.Probe
		script string
		calls  []probeCall
	}{
		{"success", types.Probe{InitialDelaySeconds: 3, PeriodSeconds: 2}, "0011", []probeCall{{7 * s, true}}},
		{"failure", types.Probe{InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 3}, "00100r0", []probeCall{{3 * s, true}, {6 * s, false}}},
		{"status", types.Probe{InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 2}, "ss1", []probeCall{{2 * s, false}, {3 * s, true}}},
		{"consecutive successes", types.Probe{PeriodSeconds: 1, SuccessThreshold: 2}, "1010110", []probeCall{{6 * s, true}}},
		{"defaults", types.Probe{}, strings.Repeat("0", 20) + "1", []probeCall{{100 * s, false}, {105 * s, true}}},
	} {
		c.p.HTTPGet = get
		calls, times := runProbe(t, c.p, c.script)
		if !reflect.DeepEqual(calls, c.calls) {
			t.Errorf("%s: callbacks %v, want %v", c.name, calls, c.calls)
		}
		for i, at := range times {
			if want := c.p.GetInitialDelay() + time.Duration(i)*c.p.GetPeriod(); at != want {
				t.Errorf("%s: probe %d at %s, want %s", c.name, i, at, want)
			}
		}
	}
}

func TestStallTransitions(t *testing.T) {
	for _, p := range []string{"pending", "waiting", "starting", "running", "stalled", "succeeded", "failed", "cancelled", "skipped"} {
		n := &TaskNode{Name: "a", Phase: p, Message: "m", mu: &sync.Mutex{}}
		_, ok := n.markStalled(time.Second)
		if can := p == "starting" || p == "running"; ok != can {
			t.Errorf("markStalled from %s: %v", p, ok)
		} else if !can && (n.getPhase() != p || n.getMessage() != "m") {
			t.Errorf("markStalled changed %s to %s", p, n.getPhase())
		} else if can {
			if n.getPhase() != "stalled" {
				t.Errorf("phase %s", n.getPhase())
			}
			if _, ok := n.unstall(); !ok || n.getPhase() != p {
				t.Errorf("unstall gives %s, want %s", n.getPhase(), p)
			}
		}
		if p != "stalled" {
			if _, ok := n.unstall(); ok || n.getPhase() != p {
				t.Errorf("unstall changed %s", p)
			}
		}
	}
}

// The race detector reports a missing lock here.
func TestTaskNodeConcurrent(t *testing.T) {
	n := &TaskNode{Name: "a", Phase: "pending", cancel: func() {}, mu: &sync.Mutex{}}
	var wg sync.WaitGroup
	for _, f := range []func(){
		func() { n.setStatus("running", "x") }, func() { n.markStalled(time.Second) }, func() { n.unstall() },
		func() { n.nextGen() }, func() { n.getGen() }, func() { n.getPhase() }, func() { n.getMessage() },
		func() { n.setCancel(func() {}) }, func() { n.doCancel() }, func() { n.blocked() },
		func() {
			if _, err := n.MarshalJSON(); err != nil {
				t.Error(err)
			}
		},
	} {
		wg.Go(func() {
			for i := 0; i < 200; i++ {
				f()
			}
		})
	}
	wg.Wait()
	if n.getGen() != 200 {
		t.Errorf("gen is %d, want 200", n.getGen())
	}
}

func TestDispatchesFresh(t *testing.T) {
	d := dispatches{}
	if !d.fresh("c", map[string]int{"a": 1, "b": 0}) {
		t.Error("a first run must be fresh")
	}
	d.record("c", map[string]int{"a": 1, "b": 1})
	for _, c := range []struct {
		a, b int
		want bool
	}{{1, 1, false}, {2, 1, true}, {1, 2, true}, {2, 2, true}} {
		if got := d.fresh("c", map[string]int{"a": c.a, "b": c.b}); got != c.want {
			t.Errorf("fresh(%d, %d) = %v", c.a, c.b, got)
		}
	}
	if !d.fresh("other", map[string]int{"a": 1}) {
		t.Error("runs of different tasks are mixed")
	}
}

// Random graphs, compared with a transitive closure.
func TestDAGRandom(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 1500; i++ {
		n := 1 + r.Intn(6)
		name := func(i int) string { return string(rune('a' + i)) }
		d := NewDAG[bool]("g")
		var reach [6][6]bool
		edges := map[string]bool{}
		for i := 0; i < n; i++ {
			d.AddNode(name(i), true)
		}
		for k := r.Intn(2 * n); k > 0; k-- {
			a, b := r.Intn(n), r.Intn(n)
			d.AddEdge(name(a), name(b))
			reach[a][b] = true
			edges[name(a)+name(b)] = true
		}
		for k := 0; k < n; k++ {
			for a := 0; a < n; a++ {
				for b := 0; b < n; b++ {
					reach[a][b] = reach[a][b] || reach[a][k] && reach[k][b]
				}
			}
		}
		cyclic := false
		for a := 0; a < n; a++ {
			cyclic = cyclic || reach[a][a]
		}
		c := d.findCycle()
		if (c != nil) != cyclic {
			t.Fatalf("findCycle = %v for %v", c, d.Children)
		}
		if c != nil {
			if len(c) < 2 || c[0] != c[len(c)-1] {
				t.Fatalf("not a closed cycle: %v", c)
			}
			for j := 1; j < len(c); j++ {
				if !edges[c[j-1]+c[j]] {
					t.Fatalf("%v is not a path in %v", c, d.Children)
				}
			}
		}
		x, y := r.Intn(n), r.Intn(n)
		want := map[string]bool{}
		for a := 0; a < n; a++ {
			if a == x || a == y || reach[a][x] || reach[a][y] {
				want[name(a)] = true
			}
		}
		if got := d.Subgraph([]string{name(x), name(y)}); !reflect.DeepEqual(got, want) {
			t.Fatalf("Subgraph = %v, want %v", got, want)
		}
	}
}

func TestLogWriterConcurrent(t *testing.T) {
	var b bytes.Buffer
	w := &logWriter{logger: log.New(&b, "", 0), prefixSuffixProvider: func() (string, string) { return "<", ">" }}
	if n, err := w.Write([]byte("one\ntw")); n != 6 || err != nil {
		t.Error(n, err)
	}
	_, _ = w.Write([]byte("o\n"))
	if b.String() != "<one>\n<two>\n" {
		t.Errorf("got %q", b.String())
	}
	b.Reset()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Go(func() {
			for j := 0; j < 100; j++ {
				_, _ = w.Write([]byte("hello\n"))
			}
		})
	}
	wg.Wait()
	if b.String() != strings.Repeat("<hello>\n", 400) {
		t.Error("lines are mixed or lost")
	}
}

func TestTitle(t *testing.T) {
	svc := types.Task{Type: types.TaskTypeService}
	mk := func(task types.Task, phases ...string) map[string]*TaskNode {
		m := map[string]*TaskNode{}
		for i, p := range phases {
			n := "t" + string(rune('0'+i))
			m[n] = &TaskNode{Name: n, Phase: p, Task: task}
		}
		return m
	}
	for _, c := range []struct {
		nodes map[string]*TaskNode
		want  string
	}{
		{nil, "kit w"},
		{mk(svc, "failed", "running"), "kit w: failed (t0)"},
		{mk(svc, "failed", "failed"), "kit w: failed (2)"},
		{mk(svc, "running", "stalled"), "kit w: ready"},
		{mk(svc, "running", "starting"), "kit w: starting (1/2)"},
		{mk(types.Task{}, "succeeded", "skipped"), "kit w: done"},
		{mk(types.Task{}, "succeeded", "running", "pending"), "kit w: starting (1/3)"},
	} {
		if got := workflowTitle("w", c.nodes); got != c.want {
			t.Errorf("title %q, want %q", got, c.want)
		}
	}
	var b bytes.Buffer
	oldW, oldT := terminalWriter, isTerminalWriter
	defer func() { terminalWriter, isTerminalWriter = oldW, oldT }()
	terminalWriter = &b
	setTerminalTitle("x")
	ringTerminalBell()
	if b.Len() != 0 {
		t.Errorf("wrote %q to something that is not a terminal", b.String())
	}
	isTerminalWriter = func(io.Writer) bool { return true }
	setTerminalTitle("a\x1b\a\nb")
	if got := b.String(); strings.Count(got, "\x1b") != 2 || strings.Contains(got, "\n") || !strings.Contains(got, "a b") {
		t.Errorf("title is not cleaned: %q", got)
	}
	b.Reset()
	ringTerminalBell()
	if b.String() != "\a" {
		t.Errorf("bell wrote %q", b.String())
	}
}

func TestSmallRules(t *testing.T) {
	for _, p := range []string{"pending", "waiting", "starting", "running", "stalled", "succeeded", "failed", "cancelled", "skipped"} {
		for _, job := range []bool{true, false} {
			want := !(p == "succeeded" || p == "skipped" || !job && (p == "running" || p == "stalled"))
			if phase.Blocked(p, job) != want {
				t.Errorf("Blocked(%s, %v) = %v", p, job, !want)
			}
		}
	}
	for _, c := range []struct {
		failed, completed bool
		want              string
	}{{true, true, "f"}, {true, false, "f"}, {false, true, "s"}, {false, false, ""}} {
		if got := hook.ForGraph(c.failed, c.completed, "s", "f"); got != c.want {
			t.Errorf("ForGraph(%v, %v) = %q", c.failed, c.completed, got)
		}
	}
	if hook.ForTask(true, "s", "f") != "f" || hook.ForTask(false, "s", "f") != "s" {
		t.Error("ForTask")
	}
	for s, want := range map[string]int{"": -1, "a": -1, "=": 0, "a=b=c": 1, "ab=": 2} {
		if got := envvar.IndexEq(s); got != want {
			t.Errorf("IndexEq(%q) = %d", s, got)
		}
	}
	if util.GetMutex("a") != util.GetMutex("a") || util.GetMutex("a") == util.GetMutex("b") {
		t.Error("GetMutex")
	}
	s := util.NewSemaphores(map[string]int{"x": 2})
	x := s.Get("x")
	if !x.TryAcquire(2) || s.Get("x").TryAcquire(1) || !s.Get("y").TryAcquire(1) {
		t.Error("Semaphores")
	}
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kitwhitebox")
	if err != nil {
		panic(err)
	}
	if err := os.Chdir(dir); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
