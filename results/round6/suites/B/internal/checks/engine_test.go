package checks

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const service = types.TaskTypeService

// up is a service without ports that stays up.
func (e *env) up() types.Task {
	return types.Task{Type: service, Command: types.Strings{"sleep", "300"}, StalledTimeout: dur(time.Hour)}
}

func dur(d time.Duration) *metav1.Duration { return &metav1.Duration{Duration: d} }

func TestDiamondOrder(t *testing.T) {
	e := newEnv(t)
	a, b, c, d, x := e.uniq("a"), e.uniq("b"), e.uniq("c"), e.uniq("d"), e.uniq("x")
	job := func(n, sleep string, deps ...string) types.Task {
		return e.sh(fmt.Sprintf("echo +%s >> trace; sleep %s; echo -%s >> trace", n, sleep, n), deps...)
	}
	e.start(types.Tasks{
		a: job("a", "0.3"),
		b: job("b", "0.1", a),
		c: job("c", "0.8", a),
		d: job("d", "0.3", b, c),
		x: job("x", "0", d), // not requested
	}, d)
	if err := e.wait(); err != nil {
		t.Errorf("want no error, got %v", err)
	}
	e.wantOrder("+a", "-a", "+b", "-b", "+d", "-d")
	e.wantOrder("-a", "+c", "-c", "+d")
	for _, n := range []string{"+a", "-a", "+b", "+c", "+d", "-d"} {
		e.wantCount(n, 1)
	}
	e.wantCount("+x", 0)
}

// The parents finish together. No event for a child may be lost, and a child
// runs at most once for each parent.
func TestChildOfManyParentsRuns(t *testing.T) {
	e := newEnv(t)
	tasks := types.Tasks{}
	var deps, names []string
	for i := 0; i < 6; i++ {
		n := e.uniq(fmt.Sprint("p", i))
		tasks[n] = types.Task{} // no-op
		deps = append(deps, n)
	}
	for i := 0; i < 3; i++ {
		n := e.uniq(fmt.Sprint("c", i))
		tasks[n] = e.sh(fmt.Sprintf("echo c%d >> trace; sleep 0.5; echo end%d >> trace", i, i), deps...)
		names = append(names, n)
	}
	keep := e.uniq("keep")
	tasks[keep] = e.up()
	e.start(tasks, append(names, keep)...)
	for i := range names {
		e.untilTrace(fmt.Sprint("end", i), 1)
	}
	time.Sleep(500 * time.Millisecond)
	for i := range names {
		e.wantRuns(fmt.Sprint("c", i), 6)
	}
}

// The mutex and the semaphore make each task report more phases. Together that
// is more than 100, the size of the queue for the UI, which nobody reads here.
// (More tasks would use up the inotify instances of the machine.)
func TestManyPhasesWithoutUIComplete(t *testing.T) {
	e := newEnv(t)
	tasks := types.Tasks{e.uniq("root"): {}}
	var deps []string
	for i := 0; i < 18; i++ {
		n := e.uniq(fmt.Sprint("m", i))
		tasks[n] = types.Task{Dependencies: types.Strings{e.uniq("root")}, Mutex: n, Semaphore: n}
		deps = append(deps, n)
	}
	tasks[e.uniq("last")] = e.sh("echo last >> trace", deps...)
	e.start(tasks, e.uniq("last"))
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantRuns("last", 18)
}

func TestIndependentTasksRunTogether(t *testing.T) {
	e := newEnv(t)
	// each waits for the other: they pass only if they run together
	meet := func(me, other string) types.Task {
		return e.sh(fmt.Sprintf("touch %s; i=0; while [ ! -e %s ]; do sleep 0.1; i=$((i+1)); [ $i -gt 250 ] && exit 1; done; exit 0", me, other))
	}
	a, b := e.uniq("a"), e.uniq("b")
	ta, tb := meet("a", "b"), meet("b", "a")
	ta.Semaphore, tb.Semaphore = "two", "two"
	e.startWf(&types.Workflow{Tasks: types.Tasks{a: ta, b: tb}, Semaphores: map[string]int{"two": 2}}, a, b)
	if err := e.wait(); err != nil {
		t.Error(err)
	}
}

func TestInvalidWorkflows(t *testing.T) {
	ok := types.Task{Sh: "true"}
	dep := func(d ...string) types.Task { return types.Task{Sh: "true", Dependencies: d} }
	for name, c := range map[string]struct {
		tasks types.Tasks
		run   []string
		skip  []string
		want  []string
	}{
		"UnknownTask":       {types.Tasks{"a": ok}, []string{"zz"}, nil, []string{"zz"}},
		"SecondUnknown":     {types.Tasks{"a": ok}, []string{"a", "zz"}, nil, []string{"zz"}},
		"UnknownSkip":       {types.Tasks{"a": ok}, []string{"a"}, []string{"zz"}, []string{"zz"}},
		"UnknownDependency": {types.Tasks{"a": dep("zz")}, []string{"a"}, nil, []string{"a", "zz"}},
		"SelfCycle":         {types.Tasks{"a": dep("a")}, []string{"a"}, nil, []string{"cycle"}},
		"Cycle":             {types.Tasks{"a": dep("c"), "b": dep("a"), "c": dep("b"), "d": ok}, []string{"a"}, nil, []string{"cycle"}},
		"CycleBehindTask":   {types.Tasks{"a": dep("b"), "b": dep("c"), "c": dep("b")}, []string{"a"}, nil, []string{"cycle"}},
		"CommandAndSh":      {types.Tasks{"bad": {Command: types.Strings{"true"}, Sh: "true"}}, []string{"bad"}, nil, []string{"bad"}},
		"ManifestsAndSh":    {types.Tasks{"bad": {Manifests: types.Strings{"x"}, Sh: "true"}}, []string{"bad"}, nil, []string{"bad"}},
		"MissingWatch":      {types.Tasks{"a": {Sh: "true", Watch: types.Strings{"no-such-file"}}}, []string{"a"}, nil, []string{"no-such-file"}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.skip = c.skip
			e.start(c.tasks, c.run...)
			err := e.wait()
			if err == nil {
				t.Fatal("want an error")
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not name %q", err, w)
				}
			}
		})
	}
}

func TestNothingToRun(t *testing.T) {
	e := newEnv(t)
	e.start(types.Tasks{e.uniq("a"): e.sh("echo a >> trace")})
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantCount("a", 0)
}

func TestFailureStopsTheRun(t *testing.T) {
	e := newEnv(t)
	bad, child, long := e.uniq("bad"), e.uniq("child"), e.uniq("long")
	e.start(types.Tasks{
		bad:   e.sh("while [ ! -s longpid ]; do sleep 0.05; done; echo bad >> trace; exit 3"),
		child: e.sh("echo child >> trace", bad),
		long:  e.sh("echo $$ > longpid; exec sleep 300"),
	}, child, long)
	err := e.wait()
	if err == nil || !strings.Contains(err.Error(), bad) {
		t.Errorf("want an error that names %q, got %v", bad, err)
	}
	if err != nil && (strings.Contains(err.Error(), long) || strings.Contains(err.Error(), child)) {
		t.Errorf("error names a task that did not fail: %v", err)
	}
	e.wantCount("bad", 1)
	e.wantCount("child", 0)
	if alive(e.pid("longpid")) {
		t.Error("a process survives the engine")
	}
}

func TestCommandNotFoundFails(t *testing.T) {
	e := newEnv(t)
	a := e.uniq("a")
	e.start(types.Tasks{a: {Command: types.Strings{"./no-such-program"}}}, a)
	if err := e.wait(); err == nil || !strings.Contains(err.Error(), a) {
		t.Errorf("want an error that names %q, got %v", a, err)
	}
}

func TestOnFailureRestartsUntilSuccess(t *testing.T) {
	e := newEnv(t)
	a, child := e.uniq("a"), e.uniq("child")
	ta := e.sh("echo try >> trace; [ -e second ] && { echo ok >> trace; exit 0; }; touch second; exit 1")
	ta.RestartPolicy = "OnFailure"
	ta.Semaphore = "s" // a failed run must give these back
	ta.Mutex = "OnFailureRestarts"
	e.startWf(&types.Workflow{Tasks: types.Tasks{a: ta, child: e.sh("echo child >> trace", a)}, Semaphores: map[string]int{"s": 1}}, child)
	e.untilTrace("try", 1)
	start := time.Now()
	e.untilTrace("try", 2)
	if d := time.Since(start); d < time.Second {
		t.Errorf("restarted after %s, want a pause", d)
	}
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantCount("try", 2)
	e.wantOrder("ok", "child")
	e.wantCount("child", 1)
}

func TestRestartPolicies(t *testing.T) {
	e := newEnv(t)
	policy := func(name, p, exit string, typ types.TaskType) types.Task {
		x := e.sh("echo " + name + " >> trace; exit " + exit)
		x.RestartPolicy, x.Type = p, typ
		return x
	}
	e.start(types.Tasks{
		e.uniq("always"):   policy("always", "Always", "0", ""),
		e.uniq("svc"):      policy("svc", "", "0", service),
		e.uniq("svcfail"):  policy("svcfail", "", "1", service),
		e.uniq("svcnever"): policy("svcnever", "Never", "0", service),
		e.uniq("onfail"):   policy("onfail", "OnFailure", "0", ""),
		e.uniq("job"):      policy("job", "", "0", ""),
		e.uniq("keep"):     e.up(),
	}, e.uniq("always"), e.uniq("svc"), e.uniq("svcfail"), e.uniq("svcnever"), e.uniq("onfail"), e.uniq("job"), e.uniq("keep"))
	for _, n := range []string{"always", "svc", "svcfail"} {
		e.untilTrace(n, 3)
	}
	for _, n := range []string{"svcnever", "onfail", "job"} {
		e.wantCount(n, 1)
	}
	if !e.running() {
		t.Error("the engine stopped while tasks must restart")
	}
}

// A job is done, the service that it needs is still up: the engine exits
// and stops the service.
func TestServiceUnblocksChildAndStops(t *testing.T) {
	e := newEnv(t)
	svc, job := e.uniq("svc"), e.uniq("job")
	ts := e.sh("echo $$ > svcpid; exec sleep 300")
	ts.Type = service
	e.start(types.Tasks{svc: ts, job: e.sh("while [ ! -s svcpid ]; do sleep 0.05; done; kill -0 $(cat svcpid) && echo job >> trace", svc)}, job)
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantCount("job", 1)
	if alive(e.pid("svcpid")) {
		t.Error("the service survives the engine")
	}
}

func TestRunningJobBlocksChild(t *testing.T) {
	e := newEnv(t)
	a, b := e.uniq("a"), e.uniq("b")
	ta := e.sh("echo +a >> trace; sleep 1.5; echo -a >> trace")
	ta.StalledTimeout = dur(300 * time.Millisecond) // stalled is not done
	e.start(types.Tasks{a: ta, b: e.sh("echo b >> trace", a)}, b)
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantOrder("+a", "-a", "b")
}

// Children of a service with ports wait for the port. The check itself
// listens, so it decides when the port opens.
func TestPortReadiness(t *testing.T) {
	e := newEnv(t)
	svc, job := e.uniq("svc"), e.uniq("job")
	port := freePort(t)
	ts := e.sh("echo up >> trace; exec sleep 300")
	ts.Ports = types.Ports{{ContainerPort: 1, HostPort: uint16(port)}}
	ts.ReadinessProbe = &types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(port)}, PeriodSeconds: 1}
	e.start(types.Tasks{svc: ts, job: e.sh("echo job >> trace", svc)}, job)
	e.untilTrace("up", 1)
	time.Sleep(2500 * time.Millisecond)
	e.wantCount("job", 0)
	l, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", port))
	if err != nil {
		t.Skip("port taken")
	}
	defer l.Close()
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantCount("job", 1)
	e.wantCount("up", 1)
}

func TestHTTPReadiness(t *testing.T) {
	e := newEnv(t)
	svc, job := e.uniq("svc"), e.uniq("job")
	var good atomic.Bool
	var bad atomic.Int32
	port := freePort(t)
	srv := &http.Server{Addr: fmt.Sprintf("localhost:%d", port), Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ready" || !good.Load() {
			bad.Add(1)
			w.WriteHeader(503)
		}
	})}
	go srv.ListenAndServe()
	defer srv.Close()
	ts := e.sh("echo up >> trace; exec sleep 300")
	ts.Ports = types.Ports{{ContainerPort: uint16(port)}} // see REPORT.md: without ports, the probe does not hold children
	ts.ReadinessProbe = &types.Probe{HTTPGet: &types.HTTPGetAction{Port: uint16(port), Path: "/ready"}, PeriodSeconds: 1}
	e.start(types.Tasks{svc: ts, job: e.sh("echo job >> trace", svc)}, job)
	e.until("two probes", func() bool { return bad.Load() >= 2 })
	time.Sleep(200 * time.Millisecond)
	e.wantCount("job", 0)
	good.Store(true)
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantCount("job", 1)
}

// Without a probe of its own, a service with ports is ready when the first
// host port is open (the default period is 5s).
func TestDefaultPortReadiness(t *testing.T) {
	e := newEnv(t)
	svc, job := e.uniq("svc"), e.uniq("job")
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ts := e.sh("exec sleep 300")
	ts.Ports = types.Ports{{ContainerPort: 1, HostPort: uint16(l.Addr().(*net.TCPAddr).Port)}}
	e.start(types.Tasks{svc: ts, job: e.sh("echo job >> trace", svc)}, job)
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantCount("job", 1)
}

func testProbeKills(t *testing.T, set func(*types.Task, *types.Probe)) {
	e := newEnv(t)
	svc, keep := e.uniq("svc"), e.uniq("keep")
	ts := e.sh("echo $$ > pid; exec sleep 300")
	ts.Type = service
	set(&ts, &types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(freePort(t))}, PeriodSeconds: 1, FailureThreshold: 2})
	e.start(types.Tasks{svc: ts, keep: e.up()}, svc, keep)
	pid := e.pid("pid")
	e.until("the failed probe stops the process", func() bool { return !alive(pid) })
}

func TestLivenessFailureStopsProcess(t *testing.T) {
	testProbeKills(t, func(x *types.Task, p *types.Probe) { x.LivenessProbe = p })
}

func TestReadinessFailureStopsProcess(t *testing.T) {
	testProbeKills(t, func(x *types.Task, p *types.Probe) { x.ReadinessProbe = p })
}

func TestLivenessSuccessKeepsProcess(t *testing.T) {
	e := newEnv(t)
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	svc := e.uniq("svc")
	ts := e.sh("echo up >> trace; echo $$ > pid; exec sleep 300")
	ts.LivenessProbe = &types.Probe{TCPSocket: &types.TCPSocketAction{Port: uint16(l.Addr().(*net.TCPAddr).Port)}, PeriodSeconds: 1, FailureThreshold: 1}
	e.start(types.Tasks{svc: ts}, svc)
	pid := e.pid("pid")
	time.Sleep(3500 * time.Millisecond)
	if !alive(pid) || e.count("up") != 1 {
		t.Error("the service did not stay up with a good liveness probe")
	}
}

func TestSkip(t *testing.T) {
	e := newEnv(t)
	old, now := time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour)
	for n, m := range map[string]time.Time{"src": old, "new-target": now, "older-target": old.Add(-time.Hour)} {
		e.write(n, "x")
		if err := os.Chtimes(e.path(n), m, m); err != nil {
			t.Fatal(err)
		}
	}
	mk := func(n string, targets ...string) types.Task {
		x := e.sh("echo " + n + " >> trace")
		x.Watch, x.Targets = types.Strings{"src"}, targets
		return x
	}
	asked := mk("asked")
	asked.Watch = nil
	tasks := types.Tasks{
		e.uniq("asked"):    asked,
		e.uniq("fresh"):    mk("fresh", "new-target"),
		e.uniq("stale"):    mk("stale", "older-target"),
		e.uniq("missing"):  mk("missing", "no-target"),
		e.uniq("onestale"): mk("onestale", "new-target", "older-target"),
		e.uniq("none"):     mk("none"),
		e.uniq("child"):    e.sh("echo child >> trace", e.uniq("asked"), e.uniq("fresh")),
	}
	e.skip = []string{e.uniq("asked")}
	var names []string
	for n := range tasks {
		names = append(names, n)
	}
	e.start(tasks, names...)
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	for n, want := range map[string]int{"asked": 0, "fresh": 0, "stale": 1, "missing": 1, "onestale": 1, "none": 1} {
		e.wantCount(n, want)
	}
	e.wantRuns("child", 2)
}

func testLimit(t *testing.T, limit int, set func(*types.Task)) {
	e := newEnv(t)
	tasks := types.Tasks{}
	var names []string
	for i := 0; i < 5; i++ {
		x := e.sh(fmt.Sprintf("echo +%d >> trace; sleep 0.4; echo -%d >> trace", i, i))
		set(&x)
		n := e.uniq(fmt.Sprint(i))
		tasks[n] = x
		names = append(names, n)
	}
	e.startWf(&types.Workflow{Tasks: tasks, Semaphores: map[string]int{"two": 2, "one": 1}}, names...)
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	if n := e.maxOverlap(); n > limit {
		t.Errorf("%d tasks ran together, want at most %d", n, limit)
	}
	if n := len(e.trace()); n != 10 {
		t.Errorf("trace has %d lines, want 10", n)
	}
}

func TestMutexExcludes(t *testing.T) {
	testLimit(t, 1, func(x *types.Task) { x.Mutex = "TestMutexExcludes" })
}

func TestSemaphoreOne(t *testing.T) { testLimit(t, 1, func(x *types.Task) { x.Semaphore = "one" }) }

func TestSemaphoreTwo(t *testing.T) { testLimit(t, 2, func(x *types.Task) { x.Semaphore = "two" }) }

func TestUndeclaredSemaphoreDoesNotBlock(t *testing.T) {
	e := newEnv(t)
	x := e.sh("echo a >> trace")
	x.Semaphore = "undeclared"
	e.start(types.Tasks{e.uniq("a"): x}, e.uniq("a"))
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantCount("a", 1)
}

func TestEnvironment(t *testing.T) {
	e := newEnv(t)
	specFile := e.path("spec.env")
	e.write("spec.env", "# comment\n\n  F=specfile  \nG=specfile\nH=specfile\nI=specfile\n")
	e.write("task.env", "H=taskfile\nI=taskfile\nJ=a=b c\n")
	rel := specFile
	x := e.sh(`echo "$CHECK_INHERITED|$CHECK_OVERRIDE|$S|$T|$F|$G|$H|$I|$J" > got`)
	x.Env = types.EnvVars{"T": "task", "I": "task", "S": "task"}
	x.Envfile = types.Envfile{"task.env"}
	// the spec env file is relative to the working directory of the engine
	wd, _ := os.Getwd()
	if r, ok := strings.CutPrefix(rel, wd+"/"); ok {
		rel = r
	}
	y := e.sh(`echo "$S|$T" > got2`)
	e.startWf(&types.Workflow{
		Tasks:   types.Tasks{e.uniq("a"): x, e.uniq("b"): y},
		Env:     types.EnvVars{"CHECK_OVERRIDE": "spec", "S": "spec", "T": "spec", "G": "spec"},
		Envfile: types.Envfile{rel},
	}, e.uniq("a"), e.uniq("b"))
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	if got, want := strings.TrimSpace(e.read("got")), "inherited|spec|task|task|specfile|spec|taskfile|task|a=b c"; got != want {
		t.Errorf("environment is %q, want %q", got, want)
	}
	if got := strings.TrimSpace(e.read("got2")); got != "spec|spec" {
		t.Errorf("the env of a task leaks to another task: %q", got)
	}
}

func TestMissingEnvfileFails(t *testing.T) {
	e := newEnv(t)
	x := e.sh("echo a >> trace")
	x.Envfile = types.Envfile{"no-such.env"}
	e.start(types.Tasks{e.uniq("a"): x}, e.uniq("a"))
	if err := e.wait(); err == nil {
		t.Error("want an error")
	}
	e.wantCount("a", 0)
}

func TestOutputAndLogs(t *testing.T) {
	e := newEnv(t)
	plain, own := e.uniq("plain"), e.uniq("own")
	x := e.sh("echo own-line")
	x.Log = e.path("own.log")
	e.start(types.Tasks{plain: e.sh("echo plain-out; echo plain-err >&2; for i in 1 2 3 4 5; do echo row-$i; done"), own: x}, plain, own)
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	b, err := os.ReadFile("logs/" + plain + ".log")
	if err != nil {
		t.Error(err)
	}
	for _, w := range []string{"plain-out", "plain-err", "row-1\nrow-2\nrow-3\nrow-4\nrow-5\n"} {
		if !strings.Contains(string(b), w) {
			t.Errorf("log file %q lacks %q", b, w)
		}
	}
	out := e.out.String()
	for _, w := range []string{"plain-out", "plain-err", "row-1", "row-5"} {
		n := 0
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, w) {
				n++
				if !strings.Contains(l, plain) {
					t.Errorf("output line %q does not name its task", l)
				}
			}
		}
		if n != 1 {
			t.Errorf("%q is on %d lines of the output, want 1", w, n)
		}
	}
	if got := e.read("own.log"); !strings.Contains(got, "own-line") {
		t.Errorf("own log file is %q", got)
	}
	if strings.Contains(out, "own-line") {
		t.Error("output of a task with its own log file is also in the main output")
	}
}

func TestTaskHooks(t *testing.T) {
	e := newEnv(t)
	hook := func(n string) types.Task { return e.sh("sleep 0.5; echo " + n + " >> trace") }
	lc := &types.Lifecycle{OnSuccess: "hs", OnFailure: "hf"}
	good := e.sh("echo good >> trace")
	good.Lifecycle = lc
	// the hook of the last task must finish, although the engine is exiting
	e.start(types.Tasks{e.uniq("good"): good, "hs": hook("hs"), "hf": hook("hf")}, e.uniq("good"))
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantOrder("good", "hs")
	e.wantCount("hs", 1)
	e.wantCount("hf", 0)
}

func TestTaskFailureHook(t *testing.T) {
	e := newEnv(t)
	bad := e.sh("echo bad >> trace; exit 1")
	bad.Lifecycle = &types.Lifecycle{OnSuccess: "hs", OnFailure: "hf"}
	e.start(types.Tasks{e.uniq("bad"): bad, "hs": e.sh("echo hs >> trace"), "hf": e.sh("sleep 0.5; echo hf >> trace")}, e.uniq("bad"))
	if err := e.wait(); err == nil || !strings.Contains(err.Error(), e.uniq("bad")) {
		t.Errorf("want an error that names the task, got %v", err)
	}
	e.wantOrder("bad", "hf")
	e.wantCount("hf", 1)
	e.wantCount("hs", 0)
}

func TestBadHooksDoNotFailTheTask(t *testing.T) {
	e := newEnv(t)
	a, b := e.sh("echo a >> trace"), e.sh("echo b >> trace", e.uniq("a"))
	a.Lifecycle = &types.Lifecycle{OnSuccess: "hbad"}
	b.Lifecycle = &types.Lifecycle{OnSuccess: "no-such-task"}
	e.start(types.Tasks{e.uniq("a"): a, e.uniq("b"): b, "hbad": e.sh("exit 1")}, e.uniq("b"))
	if err := e.wait(); err != nil {
		t.Error(err)
	}
	e.wantOrder("a", "b")
}

func TestGraphHooks(t *testing.T) {
	for name, c := range map[string]struct {
		script    string
		interrupt bool
		want      string
	}{
		"Success":   {"echo a >> trace", false, "hs"},
		"Failure":   {"echo a >> trace; exit 1", false, "hf"},
		"Interrupt": {"echo a >> trace; exec sleep 300", true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.startWf(&types.Workflow{
				TerminationGracePeriodSeconds: one(),
				Tasks:                         types.Tasks{e.uniq("a"): e.sh(c.script), "hs": e.sh("echo hs >> trace"), "hf": e.sh("echo hf >> trace")},
				Lifecycle:                     &types.Lifecycle{OnSuccess: "hs", OnFailure: "hf"},
			}, e.uniq("a"))
			e.untilTrace("a", 1)
			if c.interrupt {
				e.cancel()
			}
			if err := e.wait(); (err != nil) != (c.want == "hf") {
				t.Errorf("unexpected result %v", err)
			}
			for _, h := range []string{"hs", "hf"} {
				n := 0
				if h == c.want {
					n = 1
				}
				e.wantCount(h, n)
			}
		})
	}
}

// Cancel sends TERM to the process group, gives it time for a clean exit,
// and kills what is left after the grace period. The scripts trap TERM in a
// child of the shell, because the engine now kills the first process at once
// (see REPORT.md).
func TestInterrupt(t *testing.T) {
	e := newEnv(t)
	polite, stubborn, waiter, child := e.uniq("polite"), e.uniq("stubborn"), e.uniq("waiter"), e.uniq("child")
	e.write("polite.sh", "trap 'sleep 0.2; echo cleaned >> trace; exit 0' TERM; echo $$ > gpid; echo up >> trace; while :; do sleep 0.1; done")
	e.write("stubborn.sh", "trap '' TERM; echo $$ > spid; echo up >> trace; while :; do sleep 0.2; done")
	tp := e.sh("sh polite.sh & wait")
	tp.Mutex = "TestInterrupt"
	tw := e.sh("echo waiter >> trace", stubborn+"0")
	tw.Mutex = "TestInterrupt"
	grace := int32(4)
	e.startWf(&types.Workflow{TerminationGracePeriodSeconds: &grace, Tasks: types.Tasks{
		polite:         tp,
		stubborn:       e.sh("sh stubborn.sh & wait"),
		stubborn + "0": e.sh("while [ ! -s gpid ]; do sleep 0.05; done"),
		waiter:         tw,
		child:          e.sh("echo child >> trace", polite),
	}}, child, stubborn, waiter)
	e.untilTrace("up", 2)
	gpid, spid := e.pid("gpid"), e.pid("spid")
	time.Sleep(300 * time.Millisecond)
	if !e.running() {
		t.Fatal("the engine stopped early")
	}
	start := time.Now()
	e.cancel()
	if err := e.wait(); err != nil {
		t.Errorf("an interrupt is not a failure, got %v", err)
	}
	if d := time.Since(start); d < 3*time.Second {
		t.Errorf("stopped after %s, before the grace period of 4s", d)
	}
	e.wantCount("cleaned", 1)
	e.wantCount("waiter", 0)
	e.wantCount("child", 0)
	for _, pid := range []int{gpid, spid} {
		for i := 0; alive(pid); i++ {
			if i > 400 {
				t.Fatal("a process survives the engine")
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// A change stops the old instance, starts a new one after it, and never
// runs two at once. Children run again too.
func TestWatchRestartsService(t *testing.T) {
	e := newEnv(t)
	e.write("src/deep/f", "0")
	e.write("svc.sh", "trap 'sleep 0.3; echo -svc >> trace; exit 0' TERM; echo +svc >> trace; cat src/deep/f >> seen; while :; do sleep 0.1; done")
	svc, child, keep := e.uniq("svc"), e.uniq("child"), e.uniq("keep")
	ts := e.sh("sh svc.sh & wait")
	ts.Type, ts.Watch = service, types.Strings{"src"}
	grace := int32(5)
	e.startWf(&types.Workflow{TerminationGracePeriodSeconds: &grace, Tasks: types.Tasks{svc: ts, child: e.sh("echo child >> trace", svc), keep: e.up()}}, child, keep)
	e.untilTrace("+svc", 1)
	e.untilTrace("child", 1)
	for i := 1; i <= 2; i++ {
		time.Sleep(300 * time.Millisecond)
		e.write("src/deep/f", fmt.Sprint(i))
		e.untilTrace("+svc", i+1)
		e.untilTrace("child", i+1)
	}
	time.Sleep(700 * time.Millisecond)
	if n := e.maxOverlap(); n != 1 {
		t.Errorf("%d instances ran together: %v", n, e.trace())
	}
	if s := e.read("seen"); !strings.HasSuffix(s, "2") {
		t.Errorf("the last instance did not see the last change: %q", s)
	}
}

func TestWatchFileNewDirAndDebounce(t *testing.T) {
	e := newEnv(t)
	e.write("one", "0")
	e.write("tree/x", "0")
	mk := func(n, w string) types.Task {
		x := e.sh("echo " + n + " >> trace")
		x.Watch = types.Strings{w}
		return x
	}
	e.start(types.Tasks{
		e.uniq("file"): mk("file", "one"), e.uniq("tree"): mk("tree", "tree"),
		e.uniq("other"): e.sh("echo other >> trace"), e.uniq("keep"): e.up(),
	}, e.uniq("file"), e.uniq("tree"), e.uniq("other"), e.uniq("keep"))
	for _, n := range []string{"file", "tree", "other"} {
		e.untilTrace(n, 1)
	}
	time.Sleep(300 * time.Millisecond)
	// Quick writes cause one run. A loaded machine can pause the check or the
	// engine between two writes, so one good round out of four is enough.
	good := false
	for round := 0; round < 4 && !good; round++ {
		before := e.count("file")
		for i := 0; i < 60; i++ {
			e.write("one", fmt.Sprint(i))
			time.Sleep(5 * time.Millisecond)
		}
		e.untilTrace("file", before+1)
		time.Sleep(time.Second)
		good = e.count("file")-before <= 3
	}
	if !good {
		t.Errorf("60 quick writes cause many runs: %v", e.trace())
	}
	e.wantCount("tree", 1)
	if err := os.Mkdir(e.path("tree/new"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.untilTrace("tree", 2) // a new entry is a change
	time.Sleep(500 * time.Millisecond)
	n := e.count("tree")
	e.write("tree/new/f", "1")
	e.untilTrace("tree", n+1)
	e.wantCount("other", 1)
}

// A restart that is pending after a failure must not add a second run after
// a watched file already started a new one.
func TestWatchReplacesPendingRestart(t *testing.T) {
	e := newEnv(t)
	e.write("src", "bad")
	a := e.sh("echo a >> trace; grep -q good src")
	a.RestartPolicy, a.Watch = "OnFailure", types.Strings{"src"}
	e.start(types.Tasks{e.uniq("a"): a, e.uniq("keep"): e.up()}, e.uniq("a"), e.uniq("keep"))
	e.untilTrace("a", 1)
	time.Sleep(300 * time.Millisecond)
	e.write("src", "good")
	e.untilTrace("a", 2)
	time.Sleep(4 * time.Second)
	if n := e.count("a"); n > 3 { // 3: the shell can read the file while it is empty
		t.Errorf("task ran %d times", n)
	}
}
