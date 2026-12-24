package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kitproj/kit/internal"
	"github.com/kitproj/kit/internal/types"
	"sigs.k8s.io/yaml"
)

// lib is sourced by the task scripts, which write the trace themselves.
// One short echo to a file opened for append is atomic, so the file order is a causal order.
const lib = `
S() { o=none; if [ -f "$EV.$1" ]; then if kill -0 "$(cat "$EV.$1")" 2>/dev/null; then o=alive; else o=dead; fi; fi
 echo $$ > "$EV.$1"; echo "S $1 $o $$" >> "$EV"; }
E() { echo "E $1 $2 0" >> "$EV"; exit $2; }
H() { sleep 1; echo "H $1 x 0" >> "$EV"; }
forever() { while :; do sleep 0.2; done; }
`

type scenario struct {
	name string
	cfg  Cfg
	run  func()
}

var evMu sync.Mutex

func ev(k, t, v string, n int) {
	evMu.Lock()
	defer evMu.Unlock()
	f, err := os.OpenFile(os.Getenv("EV"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s %s %d\n", k, t, v, n)
}

func trace() []Event {
	e, _ := readEvents(os.Getenv("EV"))
	return e
}

func count(k, t string) int {
	n := 0
	for _, e := range trace() {
		if e.K == k && e.T == t {
			n++
		}
	}
	return n
}

// waitFor polls cond. A cond that never holds is recorded as event TO.
func waitFor(what string, cond func() bool) bool {
	end := time.Now().Add(40 * time.Second)
	for time.Now().Before(end) {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	ev("TO", what, "x", 0)
	os.Exit(0) // the parent stops what is left
	return false
}

func starts(t string, n int) bool {
	return waitFor(fmt.Sprintf("start-%s-%d", t, n), func() bool { return count("S", t) >= n })
}

type run struct {
	cancel context.CancelFunc
	done   chan error
	port   int
	tasks  types.Tasks
	mu     sync.Mutex
	phases map[string]string
	sse    map[string]string
}

func freePort() int {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		panic(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func start(wfYAML string, port int, req, skip []string) *run {
	return startLog(wfYAML, port, req, skip, io.Discard)
}

func startLog(wfYAML string, port int, req, skip []string, w io.Writer) *run {
	wf := &types.Workflow{}
	if err := yaml.Unmarshal([]byte(wfYAML), wf); err != nil {
		panic(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{cancel: cancel, done: make(chan error, 1), port: port, tasks: wf.Tasks, phases: map[string]string{}, sse: map[string]string{}}
	go func() {
		err := internal.RunSubgraph(ctx, cancel, port, false, log.New(w, "", 0), wf, req, skip)
		if err != nil && strings.Contains(err.Error(), "too many open files") {
			// the machine has no inotify instance left: this run says nothing about the code
			fmt.Fprintln(os.Stderr, "no resources:", err)
			os.Exit(noResources)
		}
		r.done <- err
	}()
	if port > 0 {
		go r.poll()
		go r.stream()
	}
	return r
}

func (r *run) url(p string) string { return fmt.Sprintf("http://localhost:%d%s", r.port, p) }

// poll records each change of a phase that GET /dag shows.
func (r *run) poll() {
	for {
		time.Sleep(20 * time.Millisecond)
		resp, err := http.Get(r.url("/dag"))
		if err != nil {
			continue
		}
		var d struct {
			Nodes map[string]struct {
				Phase string `json:"phase"`
			} `json:"nodes"`
		}
		err = json.NewDecoder(resp.Body).Decode(&d)
		resp.Body.Close()
		if err != nil {
			continue
		}
		for n, x := range d.Nodes {
			if len(n) > 1 && n[0] == 'n' {
				continue // the no-op tasks of wide are not in the model
			}
			r.mu.Lock()
			if r.phases[n] != x.Phase {
				r.phases[n] = x.Phase
				ev("PH", n, x.Phase, 0)
			}
			r.mu.Unlock()
		}
	}
}

func (r *run) stream() {
	for {
		time.Sleep(20 * time.Millisecond)
		resp, err := http.Get(r.url("/events"))
		if err != nil {
			continue
		}
		s := bufio.NewScanner(resp.Body)
		s.Buffer(nil, 1<<20)
		for s.Scan() {
			var x struct{ Name, Phase string }
			if json.Unmarshal([]byte(strings.TrimPrefix(s.Text(), "data: ")), &x) == nil {
				r.mu.Lock()
				r.sse[x.Name] = x.Phase
				r.mu.Unlock()
			}
		}
		resp.Body.Close()
		return
	}
}

func (r *run) phase(t, p string) bool {
	return waitFor("phase-"+t+"-"+p, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.phases[t] == p })
}

func (r *run) ssePhase(t, p string) bool {
	return waitFor("sse-"+t+"-"+p, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.sse[t] == p })
}

func (r *run) stop() {
	ev("C", "x", "x", 0)
	r.cancel()
	r.finish()
}

// finish records the return of RunSubgraph and the processes that it left alive.
func (r *run) finish() {
	select {
	case err := <-r.done:
		if err == nil {
			ev("R", "x", "nil", 0)
		} else {
			fmt.Fprintln(os.Stderr, "returned:", err)
			ev("R", "x", "err", 0)
			for t := range r.tasks {
				if strings.Contains(err.Error(), t) {
					ev("F", t, "x", 0)
				}
			}
		}
	case <-time.After(45 * time.Second):
		ev("X", "HANG", "x", 0)
		return
	}
	for _, e := range trace() {
		if e.K == "S" || e.K == "G" {
			end := time.Now().Add(3 * time.Second)
			for alive(e.N) && time.Now().Before(end) {
				time.Sleep(20 * time.Millisecond)
			}
			if alive(e.N) {
				ev("L", e.T, e.K, 0)
			}
		}
	}
}

// alive tells if the process exists and is not a zombie.
func alive(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	return len(f) > 0 && f[0] != "Z" && f[0] != "X"
}

func runOne(name string) {
	for _, s := range append(scenarios, defects...) {
		if s.name == name {
			s.run()
			return
		}
	}
	os.Exit(2)
}

// probeServer answers each probe with the next code of seq (the last one repeats) and records it.
func probeServer(t string, seq []int) int {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		panic(err)
	}
	var i int32 = -1
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := int(atomic.AddInt32(&i, 1))
			if n >= len(seq) {
				n = len(seq) - 1
			}
			if r.URL.Path != "/probe" {
				w.WriteHeader(404)
				ev("P", t, "fail", 404)
				return
			}
			if seq[n] < 300 {
				ev("P", t, "ok", seq[n])
			} else {
				ev("P", t, "fail", seq[n])
			}
			w.WriteHeader(seq[n])
		}))
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func dead(t string) bool {
	for _, e := range trace() {
		if e.K == "S" && e.T == t && alive(e.N) {
			return false
		}
	}
	return true
}

func simple(wf string, req, skip []string) func() {
	return func() { start(wf, 0, req, skip).finish() }
}

func write(path, s string) {
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	if err := os.WriteFile(path, []byte(s), 0644); err != nil {
		panic(err)
	}
}

func touch(path string, ago time.Duration) {
	write(path, "x")
	t := time.Now().Add(-ago)
	if err := os.Chtimes(path, t, t); err != nil {
		panic(err)
	}
}

const diamond = `
tasks:
  a: {sh: ". ./lib.sh; S a; sleep 0.3; E a 0"}
  b: {sh: ". ./lib.sh; S b; sleep %s; E b 0", dependencies: [a]}
  c: {sh: ". ./lib.sh; S c; sleep %s; E c 0", dependencies: [a]}
  d: {sh: ". ./lib.sh; S d; sleep 0.5; E d 0", dependencies: [b, c]}
  e: {sh: ". ./lib.sh; S e; E e 0", dependencies: d}
  z: {sh: ". ./lib.sh; S z; E z 0", dependencies: [a]}
`

var diamondCfg = Cfg{
	Tasks: []string{"a", "b", "c", "d", "e", "z"},
	Deps:  map[string][]string{"b": {"a"}, "c": {"a"}, "d": {"b", "c"}, "e": {"d"}, "z": {"a"}},
	Req:   []string{"e"}, Title: "done",
}

func bad(name, wf string, req, skip []string) scenario {
	return scenario{name, Cfg{Tasks: []string{"a", "b"}, Invalid: true}, simple(wf, req, skip)}
}

func probeKill(kind string) scenario {
	return scenario{kind, Cfg{Tasks: []string{"s", "c"}, Deps: map[string][]string{"c": {"s"}}, Service: []string{"s"}, Req: []string{"s"},
		Probed: map[string]int{"s": 99}, KillAt: map[string]int{"s": 2}, Must: []string{"S s", "K s"}},
		func() {
			seq := []int{503, 404, 503}
			if kind == "liveness" {
				seq = []int{200, 503, 200, 503, 200, 503, 503}
			}
			p := probeServer("s", seq)
			r := start(fmt.Sprintf(`
terminationGracePeriodSeconds: 1
tasks:
  s: {sh: ". ./lib.sh; S s; forever", %sProbe: "http://localhost:%d/probe?initialDelay=1s&period=1s&failureThreshold=2"}
`, kind, p), 0, []string{"s"}, nil)
			starts("s", 1)
			if waitFor("killed-s", func() bool { return dead("s") }) {
				ev("K", "s", "x", 0)
			}
			r.stop()
		}}
}

func names(p string, n int) []string {
	var x []string
	for i := 0; i < n; i++ {
		x = append(x, fmt.Sprintf("%s%d", p, i))
	}
	return x
}

func wide(n int) string {
	b := &bytes.Buffer{}
	// a mutex and a semaphore make each no-op task report its status seven times
	fmt.Fprintf(b, "semaphores: {m: 100}\ntasks:\n")
	for _, t := range names("n", n) {
		fmt.Fprintf(b, "  %s: {mutex: %s, semaphore: m}\n", t, t)
	}
	fmt.Fprintf(b, "  z: {sh: '. ./lib.sh; S z; E z 0', dependencies: [%s]}\n", strings.Join(names("n", n), ","))
	return b.String()
}

var scenarios = []scenario{
	{"diamond1", diamondCfg, simple(fmt.Sprintf(diamond, "0.3", "1"), []string{"e"}, nil)},
	{"diamond2", diamondCfg, simple(fmt.Sprintf(diamond, "0.1", "2"), []string{"e"}, nil)},
	{"diamond3", diamondCfg, simple(fmt.Sprintf(diamond, "1.5", "0"), []string{"e"}, nil)},

	// a failed job that must not restart stops the graph, and its hooks run to their end
	{"fail", Cfg{Tasks: []string{"culprit", "b", "l"}, Deps: map[string][]string{"b": {"culprit"}}, Req: []string{"b", "l"}, Title: "failed",
		Hooks: []Hook{{"h1", "culprit", "fail"}, {"h2", "culprit", "ok"}, {"g1", "", "fail"}, {"g2", "", "ok"}}, Must: []string{"S culprit", "S l"}},
		simple(`
terminationGracePeriodSeconds: 1
lifecycle: {onSuccess: g2, onFailure: g1}
tasks:
  culprit: {sh: ". ./lib.sh; S culprit; while [ ! -f $EV.l ]; do sleep 0.1; done; E culprit 3", lifecycle: {onSuccess: h2, onFailure: h1}}
  b: {sh: ". ./lib.sh; S b; E b 0", dependencies: [culprit]}
  l: {sh: ". ./lib.sh; S l; forever"}
  h1: {sh: ". ./lib.sh; H h1"}
  h2: {sh: ". ./lib.sh; H h2"}
  g1: {sh: ". ./lib.sh; H g1"}
  g2: {sh: ". ./lib.sh; H g2"}
`, []string{"b", "l"}, nil)},

	{"hooks", Cfg{Tasks: []string{"a", "b"}, Deps: map[string][]string{"b": {"a"}}, Req: []string{"b"},
		Hooks: []Hook{{"h1", "a", "fail"}, {"h2", "a", "ok"}, {"h3", "b", "ok"}, {"g1", "", "fail"}, {"g2", "", "ok"}}},
		simple(`
lifecycle: {onSuccess: g2, onFailure: g1}
tasks:
  a: {sh: ". ./lib.sh; S a; E a 0", lifecycle: {onSuccess: h2, onFailure: h1}}
  b: {sh: ". ./lib.sh; S b; E b 0", dependencies: [a], lifecycle: {onSuccess: h3, onFailure: missing}}
  h1: {sh: ". ./lib.sh; H h1"}
  h2: {sh: ". ./lib.sh; H h2"}
  h3: {sh: ". ./lib.sh; H h3"}
  g1: {sh: ". ./lib.sh; H g1"}
  g2: {sh: ". ./lib.sh; H g2"}
`, []string{"b"}, nil)},

	{"interrupt", Cfg{Tasks: []string{"s", "c"}, Service: []string{"s"}, Req: []string{"s"}, Title: "ready",
		Hooks: []Hook{{"g1", "", "fail"}, {"g2", "", "ok"}}, Must: []string{"S s"}},
		func() {
			r := start(`
terminationGracePeriodSeconds: 1
lifecycle: {onSuccess: g2, onFailure: g1}
tasks:
  s: {type: Service, sh: ". ./lib.sh; S s; forever"}
  g1: {sh: ". ./lib.sh; H g1"}
  g2: {sh: ". ./lib.sh; H g2"}
`, 0, []string{"s"}, nil)
			starts("s", 1)
			time.Sleep(500 * time.Millisecond)
			r.stop()
		}},

	// a child of the task ignores SIGTERM: it must get SIGTERM, then the grace period, then SIGKILL
	{"stubborn", Cfg{Tasks: []string{"s"}, Service: []string{"s"}, Req: []string{"s"}, Must: []string{"S s", "G s", "T s", "GRACE s"}},
		func() {
			write("child.sh", `. ./lib.sh; trap 'echo "T s x 0" >> $EV' TERM; echo "G s x $$" >> $EV; forever`)
			r := start(`
terminationGracePeriodSeconds: 5
tasks:
  s: {type: Service, sh: ". ./lib.sh; S s; sh ./child.sh & forever"}
`, 0, []string{"s"}, nil)
			waitFor("child", func() bool { return count("G", "s") > 0 })
			t0 := time.Now()
			r.stop()
			ev("GRACE", "s", "x", int(time.Since(t0).Milliseconds()))
		}},

	// default probe of a port: the child waits until the port is open; UI shows "starting"
	{"port", Cfg{Tasks: []string{"s", "c"}, Deps: map[string][]string{"c": {"s"}}, Service: []string{"s"}, Req: []string{"c"}, Probed: map[string]int{"s": 1}},
		func() {
			p := freePort()
			r := start(fmt.Sprintf(`
terminationGracePeriodSeconds: 1
tasks:
  s: {stalledTimeout: 10m, sh: ". ./lib.sh; S s; forever", ports: "%d"}
  c: {sh: ". ./lib.sh; S c; E c 0", dependencies: [s]}
`, p), freePort(), []string{"c"}, nil)
			starts("s", 1)
			r.phase("s", "starting")
			ev("P", "s", "ok", 0) // before the port opens, so that the record is never late
			l, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", p))
			if err != nil {
				fmt.Fprintln(os.Stderr, "the port was taken:", err)
				os.Exit(noResources)
			}
			go func() {
				for {
					c, err := l.Accept()
					if err != nil {
						return
					}
					c.Close()
				}
			}()
			r.finish()
		}},

	{"ready2", Cfg{Tasks: []string{"s", "c"}, Deps: map[string][]string{"c": {"s"}}, Service: []string{"s"}, Req: []string{"c"}, Probed: map[string]int{"s": 2}},
		func() {
			p := probeServer("s", []int{503, 200, 503, 200, 404, 200, 200})
			start(fmt.Sprintf(`
terminationGracePeriodSeconds: 1
tasks:
  s: {sh: ". ./lib.sh; S s; forever", ports: "%d", readinessProbe: {httpGet: {port: %d, path: /probe}, initialDelaySeconds: 1, periodSeconds: 1, successThreshold: 2, failureThreshold: 3}}
  c: {sh: ". ./lib.sh; S c; E c 0", dependencies: [s]}
`, freePort(), p), 0, []string{"c"}, nil).finish()
		}},
	probeKill("readiness"),
	probeKill("liveness"),

	{"mutex", Cfg{Tasks: []string{"a", "b", "c", "d"}, Mutex: map[string]string{"a": "m", "b": "m", "c": "m", "d": "o"}, Req: []string{"a", "b", "c", "d"}},
		simple(`
tasks:
  a: {mutex: m, sh: ". ./lib.sh; S a; sleep 1; E a 0"}
  b: {mutex: m, sh: ". ./lib.sh; S b; sleep 1; E b 0"}
  c: {mutex: m, sh: ". ./lib.sh; S c; sleep 1; E c 0"}
  d: {mutex: o, sh: ". ./lib.sh; S d; while [ $(grep -c '^E [abc]' $EV) -lt 3 ]; do sleep 0.1; done; E d 0"}
`, []string{"a", "b", "c", "d"}, nil)},

	// two seats: never three at once, and the first two must be able to meet
	{"sema", Cfg{Tasks: []string{"a", "b", "c", "d", "f"}, Seats: 2, Sem: map[string]string{"a": "m", "b": "m", "c": "m", "d": "m", "f": "m"}, Req: []string{"a", "b", "c", "d", "f"}},
		simple(func() string {
			b := "semaphores: {m: 2}\ntasks:\n"
			for _, t := range []string{"a", "b", "c", "d", "f"} {
				b += fmt.Sprintf("  %s: {semaphore: m, sh: \". ./lib.sh; S %s; while [ $(grep -c '^S' $EV) -lt 2 ]; do sleep 0.1; done; sleep 1; E %s 0\"}\n", t, t, t)
			}
			return b
		}(), []string{"a", "b", "c", "d", "f"}, nil)},

	{"cancelwait", Cfg{Tasks: []string{"a", "b", "c", "d"}, Deps: map[string][]string{"c": {"a"}, "d": {"c"}}, Mutex: map[string]string{"a": "m", "b": "m"}, Req: []string{"a", "b", "d"}},
		func() {
			r := start(`
terminationGracePeriodSeconds: 1
tasks:
  a: {mutex: m, sh: ". ./lib.sh; S a; forever"}
  b: {mutex: m, sh: ". ./lib.sh; S b; forever"}
  c: {sh: ". ./lib.sh; S c; E c 0", dependencies: [a]}
  d: {sh: ". ./lib.sh; S d; E d 0", dependencies: [c]}
`, 0, []string{"a", "b", "d"}, nil)
			waitFor("start-a-or-b", func() bool { return count("S", "a")+count("S", "b") > 0 })
			time.Sleep(500 * time.Millisecond)
			r.stop()
		}},

	{"skip", Cfg{Loose: true, Tasks: []string{"a", "b", "c", "t", "u"}, Deps: map[string][]string{"b": {"a"}, "c": {"b", "t", "u"}}, Skip: []string{"a", "t"}, Req: []string{"c"}},
		func() {
			touch("src1", 20*time.Minute)
			touch("out1", 10*time.Minute)
			touch("src2", 10*time.Minute)
			touch("out2", 20*time.Minute)
			start(`
tasks:
  a: {sh: ". ./lib.sh; S a; E a 0"}
  b: {sh: ". ./lib.sh; S b; E b 0", dependencies: [a]}
  t: {sh: ". ./lib.sh; S t; E t 0", watch: [src1], targets: [out1]}
  u: {sh: ". ./lib.sh; S u; E u 0", watch: [src2], targets: [out2]}
  c: {sh: ". ./lib.sh; S c; E c 0", dependencies: [b, t, u]}
`, 0, []string{"c"}, []string{"a"}).finish()
		}},

	{"onfailure", Cfg{Tasks: []string{"a", "b"}, Deps: map[string][]string{"b": {"a"}}, Policy: map[string]string{"a": "OnFailure"}, Req: []string{"b"}},
		simple(`
tasks:
  a: {restartPolicy: OnFailure, sh: ". ./lib.sh; S a; if [ $(grep -c '^S a' $EV) -lt 2 ]; then E a 1; fi; E a 0"}
  b: {sh: ". ./lib.sh; S b; E b 0", dependencies: [a]}
`, []string{"b"}, nil)},

	{"always", Cfg{Tasks: []string{"a", "s"}, Policy: map[string]string{"a": "Always"}, Service: []string{"s"}, Req: []string{"a", "s"}},
		func() {
			r := start(`
terminationGracePeriodSeconds: 1
tasks:
  a: {restartPolicy: Always, sh: ". ./lib.sh; S a; if [ $(grep -c '^S a' $EV) -lt 3 ]; then E a 0; fi; forever"}
  s: {type: Service, sh: ". ./lib.sh; S s; if [ $(grep -c '^S s' $EV) -lt 2 ]; then E s 1; fi; forever"}
`, 0, []string{"a", "s"}, nil)
			starts("a", 3)
			starts("s", 2)
			r.stop()
		}},

	{"svcnever", Cfg{Tasks: []string{"a", "s"}, Deps: map[string][]string{"a": {"s"}}, Service: []string{"s"}, Policy: map[string]string{"s": "Never"}, Req: []string{"a", "s"}},
		simple(`
terminationGracePeriodSeconds: 1
tasks:
  s: {type: Service, restartPolicy: Never, sh: ". ./lib.sh; S s; forever"}
  a: {sh: ". ./lib.sh; S a; while [ ! -f $EV.s ]; do sleep 0.1; done; E a 0", dependencies: [s]}
`, []string{"a", "s"}, nil)},

	// a silent service stalls, but it is still up for the child that starts later
	{"stalledsvc", Cfg{Tasks: []string{"s", "x", "c"}, Deps: map[string][]string{"c": {"s", "x"}}, Service: []string{"s"}, Req: []string{"c"}},
		simple(`
terminationGracePeriodSeconds: 1
tasks:
  s: {type: Service, stalledTimeout: 500ms, sh: ". ./lib.sh; S s; forever"}
  x: {sh: ". ./lib.sh; S x; sleep 3; E x 0"}
  c: {sh: ". ./lib.sh; S c; E c 0", dependencies: [s, x]}
`, []string{"c"}, nil)},

	{"watch", Cfg{Tasks: []string{"w", "c", "j"}, Deps: map[string][]string{"c": {"w"}}, Service: []string{"w"}, Req: []string{"w", "c", "j"}},
		func() {
			write("src/f", "0")
			write("src/sub/g", "0")
			write("wd/in", "0")
			r := start(`
terminationGracePeriodSeconds: 1
tasks:
  w: {type: Service, watch: src, sh: ". ./lib.sh; S w; forever"}
  c: {sh: ". ./lib.sh; S c; E c 0", dependencies: [w]}
  j: {workingDir: wd, watch: [in], sh: ". ../lib.sh; S j; E j 0"}
`, 0, []string{"w", "c", "j"}, nil)
			change := func(t string, n int, f func()) {
				ev("W", t, "x", 0)
				f()
				starts(t, n)
			}
			starts("w", 1)
			starts("c", 1)
			waitFor("end-j", func() bool { return count("E", "j") > 0 })
			change("w", count("S", "w")+1, func() { write("src/f", "1") })
			starts("c", 2)
			change("w", count("S", "w")+1, func() { write("src/sub/g", "1") })
			change("w", count("S", "w")+1, func() { _ = os.Mkdir("src/new", 0755) })
			time.Sleep(300 * time.Millisecond)
			change("w", count("S", "w")+1, func() { write("src/new/h", "1") })
			change("j", count("S", "j")+1, func() { write("wd/in", "1") })
			for i := 0; i < 8; i++ { // re-runs that overtake each other
				ev("W", "w", "x", 0)
				write("src/f", fmt.Sprint(i))
				time.Sleep(time.Duration(105+3*i) * time.Millisecond)
			}
			n := count("S", "w")
			change("w", n+1, func() { time.Sleep(time.Second); write("src/f", "last") })
			waitFor("one-w", func() bool {
				n := 0
				for _, e := range trace() {
					if e.K == "S" && e.T == "w" && alive(e.N) {
						n++
					}
				}
				return n == 1
			})
			r.stop()
		}},

	// more tasks than any channel has room for, without and with the UI
	{"wide", Cfg{Loose: true, Tasks: []string{"z"}, Req: []string{"z"}}, func() { start(wide(18), 0, []string{"z"}, nil).finish() }},
	{"wideui", Cfg{Loose: true, Tasks: []string{"z"}, Req: []string{"z"}}, func() { start(wide(18), freePort(), []string{"z"}, nil).finish() }},
	{"cancelstorm", Cfg{Loose: true, Tasks: []string{"z"}, Req: []string{"z"}},
		func() {
			for i := 0; i < 40; i++ {
				r := start(wide(12), 0, []string{"z"}, nil)
				time.Sleep(time.Duration(i*100) * time.Microsecond)
				r.cancel()
				select {
				case <-r.done:
				case <-time.After(45 * time.Second):
					ev("X", "HANG", "x", 0)
					return
				}
			}
			_ = os.Remove(os.Getenv("EV")) // the runs were only for the shutdown; z may have started in some
			_ = os.Remove(os.Getenv("EV") + ".z")
			start(wide(3), 0, []string{"z"}, nil).finish()
		}},

	{"ui", Cfg{Tasks: []string{"k", "a", "s", "f", "g", "q"}, Deps: map[string][]string{"a": {"k"}, "g": {"f"}}, Service: []string{"s"}, Skip: []string{"k"},
		Policy: map[string]string{"f": "OnFailure"}, Stall: []string{"q"}, Req: []string{"a", "s", "g", "q"},
		Must: []string{"S a", "S s", "S f", "S q", "INDEX 200", "LOG ok", "NOLOG 404"}},
		func() {
			r := start(`
terminationGracePeriodSeconds: 1
tasks:
  k: {sh: ". ./lib.sh; S k; E k 0"}
  a: {sh: ". ./lib.sh; S a; echo hello-from-a; E a 0", dependencies: [k]}
  s: {type: Service, stalledTimeout: 10m, sh: ". ./lib.sh; S s; forever"}
  f: {restartPolicy: OnFailure, sh: ". ./lib.sh; S f; if [ -f fix ]; then E f 0; fi; E f 1"}
  g: {sh: ". ./lib.sh; S g; E g 0", dependencies: [f]}
  q: {stalledTimeout: 2s, sh: ". ./lib.sh; S q; while [ ! -f go ]; do sleep 0.1; done; while :; do echo tick; sleep 0.1; done"}
`, freePort(), []string{"a", "s", "g", "q"}, []string{"k"})
			r.phase("k", "skipped")
			r.phase("a", "succeeded")
			r.ssePhase("a", "succeeded")
			r.phase("s", "running")
			r.phase("f", "failed")
			r.phase("g", "pending")
			r.phase("q", "stalled")
			r.ssePhase("q", "stalled")
			write("go", "x")
			r.phase("q", "running")
			if resp, err := http.Get(r.url("/")); err == nil {
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if strings.Contains(string(b), "<html") {
					ev("INDEX", fmt.Sprint(resp.StatusCode), "x", 0)
				}
			}
			if resp, err := http.Get(r.url("/logs/nosuch")); err == nil {
				ev("NOLOG", fmt.Sprint(resp.StatusCode), "x", 0)
				resp.Body.Close()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			req, _ := http.NewRequestWithContext(ctx, "GET", r.url("/logs/a"), nil)
			if resp, err := http.DefaultClient.Do(req); err == nil {
				sc := bufio.NewScanner(resp.Body)
				for sc.Scan() {
					if sc.Text() == "data: hello-from-a" {
						ev("LOG", "ok", "x", 0)
						break
					}
				}
				resp.Body.Close()
			}
			cancel()
			write("fix", "x")
			waitFor("end-g", func() bool { return count("E", "g") > 0 })
			r.phase("g", "succeeded")
			r.stop()
		}},

	bad("badreq", `{tasks: {a: {sh: ". ./lib.sh; S a; E a 0"}}}`, []string{"a", "nosuch"}, nil),
	bad("badskip", `{tasks: {a: {sh: ". ./lib.sh; S a; E a 0"}}}`, []string{"a"}, []string{"nosuch"}),
	bad("baddep", `{tasks: {a: {sh: ". ./lib.sh; S a; E a 0"}, b: {sh: ". ./lib.sh; S b; E b 0", dependencies: [a, nosuch]}}}`, []string{"a"}, nil),
	bad("badtask", `{tasks: {a: {sh: ". ./lib.sh; S a; E a 0"}, b: {sh: "true", command: "true"}}}`, []string{"a"}, nil),
	{"empty", Cfg{Tasks: []string{"a"}}, simple(`{tasks: {a: {sh: ". ./lib.sh; S a; E a 0"}}}`, nil, nil)},
}

// defects show faults of the code as it was when the suite was written. They are not part of the
// check. Run one by hand: EV=$PWD/ev.log vbharness one NAME, in a directory with lib.sh.
var defects = []scenario{
	// c succeeds and its slow hook runs; b ends meanwhile and d starts; after the hook c queues d again
	{"defect-hook", Cfg{}, simple(`
tasks:
  b: {sh: ". ./lib.sh; S b; sleep 0.5; E b 0"}
  c: {sh: ". ./lib.sh; S c; E c 0", lifecycle: {onSuccess: h}}
  d: {sh: ". ./lib.sh; S d; sleep 3; E d 0", dependencies: [b, c]}
  h: {sh: ". ./lib.sh; sleep 1; H h"}
`, []string{"d"}, nil)},
	{"defect-semaphore", Cfg{}, func() {
		r := start(`
semaphores: {m: 1}
terminationGracePeriodSeconds: 1
tasks:
  a: {semaphore: m, sh: ". ./lib.sh; S a; forever"}
  b: {semaphore: m, sh: ". ./lib.sh; S b; forever"}
`, 0, []string{"a", "b"}, nil)
		time.Sleep(time.Second)
		r.stop()
	}},
	{"defect-ready", Cfg{}, func() {
		p := probeServer("s", []int{503})
		start(fmt.Sprintf(`
terminationGracePeriodSeconds: 1
tasks:
  s: {sh: ". ./lib.sh; S s; forever", readinessProbe: "http://localhost:%d/probe?initialDelay=1s&period=1s"}
  c: {sh: ". ./lib.sh; S c; E c 0", dependencies: [s]}
`, p), 0, []string{"c"}, nil).finish()
	}},
	{"defect-liveness", Cfg{}, func() {
		p := probeServer("s", []int{503})
		r := start(fmt.Sprintf(`
terminationGracePeriodSeconds: 1
tasks:
  s: {type: Service, sh: ". ./lib.sh; S s; forever", livenessProbe: "http://localhost:%d/probe?initialDelay=1s&period=1s&failureThreshold=1"}
`, p), 0, []string{"s"}, nil)
		time.Sleep(12 * time.Second)
		r.stop()
	}},
	{"defect-term", Cfg{}, func() {
		r := start(`
terminationGracePeriodSeconds: 3
tasks:
  s: {type: Service, sh: ". ./lib.sh; trap 'sleep 0.5; echo T s x 0 >> $EV; exit 0' TERM; S s; forever"}
`, 0, []string{"s"}, nil)
		time.Sleep(time.Second)
		r.stop()
	}},
}
