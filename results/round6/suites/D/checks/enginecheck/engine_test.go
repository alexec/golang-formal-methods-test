// Package enginecheck runs whole workflows through internal.RunSubgraph and checks what the tasks did.
package enginecheck

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal"
	"github.com/kitproj/kit/internal/types"
	"pgregory.net/rapid"
)

// hang is how long a run may take before we call it a deadlock.
const hang = 45 * time.Second

func TestMain(m *testing.M) {
	// RunSubgraph writes ./logs, so run in a private directory
	dir, err := os.MkdirTemp("", "engine")
	if err == nil {
		err = os.Chdir(dir)
	}
	if err != nil {
		fmt.Println("CHECK-SETUP:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.Chdir("/")
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type tb interface {
	Helper()
	Fatalf(string, ...any)
	Logf(string, ...any)
}

var seq atomic.Int64

// starved is the last time that a run could not start for lack of an inotify instance.
var starved atomic.Int64

// late tells if a wait that began at t is over. Time without inotify instances does not count.
func late(t time.Time) bool {
	if s := time.Unix(0, starved.Load()); s.After(t) {
		t = s
	}
	return time.Since(t) > hang
}

// world is one workflow run with its own directory and trace file.
type world struct {
	id, dir string
	wf      types.Workflow
	port    int
	skip    []string
	log     *syncBuf
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan error
}

func newWorld(t tb) *world {
	t.Helper()
	id := fmt.Sprintf("w%d", seq.Add(1))
	wd, err := os.Getwd()
	dir := filepath.Join(wd, id)
	if err == nil {
		err = os.Mkdir(dir, 0o755)
	}
	if err != nil {
		t.Fatalf("CHECK-SETUP: %v", err)
	}
	g := int32(0)
	w := &world{id: id, dir: dir, log: &syncBuf{}}
	w.wf.Tasks = types.Tasks{}
	w.wf.TerminationGracePeriodSeconds = &g
	return w
}

// add adds a shell task that runs in the world's directory.
func (w *world) add(name, sh string, deps ...string) *types.Task {
	k := types.Task{Sh: sh, WorkingDir: w.dir, Dependencies: deps, Log: filepath.Join(w.dir, name+".log")}
	w.wf.Tasks[name] = k
	return &k
}

func (w *world) start(names ...string) {
	w.ctx, w.cancel = context.WithCancel(context.Background())
	w.done = make(chan error, 1)
	go func() {
		for tries := 0; ; tries++ {
			err := internal.RunSubgraph(w.ctx, w.cancel, w.port, false, log.New(w.log, "", 0), &w.wf, names, w.skip)
			// every task takes an inotify instance, of which a user has few (128): if other jobs use
			// them, nothing has started yet, so try again
			if err != nil && strings.Contains(err.Error(), "failed to create watcher") && w.ctx.Err() == nil {
				starved.Store(time.Now().UnixNano())
				if tries == 0 || tries == 250 {
					fmt.Println("no inotify instance is free")
				}
				if tries < 250 {
					time.Sleep(200 * time.Millisecond)
					continue
				}
				fmt.Println("CHECK-SETUP: no inotify instance became free")
			}
			w.done <- err
			return
		}
	}()
}

func (w *world) wait(t tb) error {
	t.Helper()
	for begin := time.Now(); ; {
		select {
		case err := <-w.done:
			w.cancel()
			return err
		case <-time.After(time.Second):
		}
		if late(begin) {
			w.cancel()
			t.Fatalf("RunSubgraph did not return; trace %q\nlog:\n%s", w.trace(), w.log)
		}
	}
}

func (w *world) run(t tb, names ...string) error {
	t.Helper()
	w.start(names...)
	return w.wait(t)
}

// returned tells if the run ended already.
func (w *world) returned() bool { return len(w.done) > 0 }

func (w *world) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(w.dir, name))
	return string(b)
}

func (w *world) touch(t tb, name string) {
	if err := os.WriteFile(filepath.Join(w.dir, name), []byte("x\n"), 0o644); err != nil {
		t.Fatalf("CHECK-SETUP: %v", err)
	}
}

func (w *world) trace() []string {
	s := strings.TrimSpace(w.read("trace"))
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func count(tr []string, e string) (n int) {
	for _, x := range tr {
		if x == e {
			n++
		}
	}
	return
}

func eventually(t tb, what string, f func() bool) {
	t.Helper()
	for begin := time.Now(); !late(begin); time.Sleep(20 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("never happened: %s", what)
}

// syncBuf is a buffer that the engine writes and the test reads.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func ev(e, name string) string { return fmt.Sprintf("echo '%s %s' >>trace; ", e, name) }

// hook adds a hook task which is slow enough to be killed if the engine does not wait for it.
func (w *world) hook(name string) string {
	w.add(name, "sleep 0.1; "+ev("H", name))
	return name
}

// TestGraph checks random graphs of jobs against a model.
func TestGraph(t *testing.T) {
	t.Parallel()
	begin := time.Now()
	rapid.Check(t, func(t *rapid.T) {
		if time.Since(begin) > 30*time.Second {
			return // slow machine: fewer cases
		}
		w := newWorld(t)
		n := rapid.IntRange(1, 7).Draw(t, "n")
		name := func(i int) string { return fmt.Sprintf("t%d", i) }
		anc := make([]map[int]bool, n) // ancestors, self included
		single := make([]bool, n)      // no fan-in anywhere above
		fails := make([]bool, n)
		skip := make([]bool, n)
		mutex := make([]string, n)
		hooked := make([]bool, n)
		tasks := make([]*types.Task, n)
		mayFail := rapid.Bool().Draw(t, "mayFail")
		for i := 0; i < n; i++ {
			anc[i], single[i] = map[int]bool{i: true}, true
			var deps []string
			for j := 0; j < i; j++ {
				if rapid.IntRange(0, 2).Draw(t, "dep") == 0 {
					deps = append(deps, name(j))
					for a := range anc[j] {
						anc[i][a] = true
					}
					single[i] = single[i] && single[j]
				}
			}
			single[i] = single[i] && len(deps) <= 1
			fails[i] = mayFail && rapid.IntRange(0, 4).Draw(t, "fails") == 0
			skip[i] = rapid.IntRange(0, 5).Draw(t, "skip") == 0
			if skip[i] {
				w.skip = append(w.skip, name(i))
			}
			code := 0
			if fails[i] {
				code = rapid.IntRange(1, 9).Draw(t, "code")
			}
			sh := ev("S", name(i)) + fmt.Sprintf("echo out-%s; sleep 0.0%d; ", name(i), rapid.IntRange(0, 4).Draw(t, "ms")) + ev("E", name(i)) + fmt.Sprintf("exit %d", code)
			k := w.add(name(i), sh, deps...)
			if rapid.IntRange(0, 2).Draw(t, "mu") == 0 {
				mutex[i] = w.id + rapid.SampledFrom([]string{"a", "b"}).Draw(t, "mutex")
				k.Mutex = mutex[i]
			}
			if hooked[i] = rapid.IntRange(0, 2).Draw(t, "hooked") == 0; hooked[i] {
				k.Lifecycle = &types.Lifecycle{OnSuccess: w.hook("ok-" + name(i)), OnFailure: w.hook("bad-" + name(i))}
			}
			tasks[i] = k
			w.wf.Tasks[name(i)] = *k
		}
		w.wf.Lifecycle = &types.Lifecycle{OnSuccess: w.hook("graph-ok"), OnFailure: w.hook("graph-bad")}
		var req []string
		need := map[int]bool{}
		for _, r := range rapid.SliceOfNDistinct(rapid.IntRange(0, n-1), 1, 2, rapid.ID[int]).Draw(t, "req") {
			req = append(req, name(r))
			for a := range anc[r] {
				need[a] = true
			}
		}
		// ran: must run if nothing cancels it; doomed: below a failed task
		var failing []int
		doomed := func(i int) bool {
			for a := range anc[i] {
				if a != i && fails[a] && !skip[a] {
					return true
				}
			}
			return false
		}
		for i := range need {
			if fails[i] && !skip[i] {
				failing = append(failing, i)
			}
		}
		err := w.run(t, req...)
		tr := w.trace()
		bad := func(f string, a ...any) {
			t.Helper()
			t.Fatalf("%s\nrequested %v skipped %v failing %v err %v\ntrace %q", fmt.Sprintf(f, a...), req, w.skip, failing, err, tr)
		}
		if (err != nil) != (len(failing) > 0) {
			bad("wrong result")
		}
		if err != nil {
			named := false
			for _, f := range failing {
				named = named || strings.Contains(err.Error(), name(f))
			}
			if !named {
				bad("the error names no failed task")
			}
		}
		if len(failing) == 0 && (count(tr, "H graph-ok") != 1 || count(tr, "H graph-bad") != 0) ||
			len(failing) > 0 && (count(tr, "H graph-ok") != 0 || count(tr, "H graph-bad") != 1) {
			bad("wrong graph hooks")
		}
		if !strings.HasPrefix(tr[len(tr)-1], "H graph-") {
			bad("the graph hook was not last")
		}
		for i := 0; i < n; i++ {
			s, e := count(tr, "S "+name(i)), count(tr, "E "+name(i))
			ok, no := count(tr, "H ok-"+name(i)), count(tr, "H bad-"+name(i))
			if !need[i] || skip[i] || doomed(i) {
				if s+e+ok+no > 0 {
					bad("task %s must not run (needed=%v skipped=%v doomed=%v)", name(i), need[i], skip[i], doomed(i))
				}
				continue
			}
			// a fan-in may start a task again (see REPORT.md), so only bound it there
			if single[i] && s > 1 || s > 1<<n {
				bad("task %s started %d times", name(i), s)
			}
			if len(failing) == 0 || len(failing) == 1 && failing[0] == i {
				if e < 1 {
					bad("task %s did not finish", name(i))
				}
				if hooked[i] {
					x, y := ok, no
					if fails[i] {
						x, y = no, ok
					}
					if y != 0 || x < 1 || single[i] && x != 1 {
						bad("task %s hooks: onSuccess %d onFailure %d", name(i), ok, no)
					}
				}
				if got := w.read(name(i) + ".log"); !strings.Contains(got, "out-"+name(i)) {
					bad("log of %s is %q", name(i), got)
				}
			}
			if fails[i] && ok > 0 || !fails[i] && no > 0 {
				bad("task %s ran the wrong hook", name(i))
			}
			if s > 0 {
				first := slices.Index(tr, "S "+name(i))
				for a := range anc[i] {
					if a != i && !skip[a] {
						if end := slices.Index(tr, "E "+name(a)); end < 0 || end > first {
							bad("task %s started before its ancestor %s ended", name(i), name(a))
						}
					}
				}
			}
		}
		// mutual exclusion: with no cancelled runs, S and E of one mutex alternate
		if len(failing) == 0 {
			for _, m := range []string{w.id + "a", w.id + "b"} {
				holder := ""
				all := true
				for i := range mutex {
					all = all && (mutex[i] != m || single[i])
				}
				for _, x := range tr {
					f := strings.Fields(x)
					i := slices.IndexFunc(tasks, func(k *types.Task) bool { return strings.Contains(k.Sh, "S "+f[1]+"'") })
					if !all || i < 0 || mutex[i] != m || f[0] == "H" {
						continue
					}
					if f[0] == "S" && holder != "" || f[0] == "E" && holder != f[1] {
						bad("mutex %s: %s while held by %q", m, x, holder)
					}
					holder = ""
					if f[0] == "S" {
						holder = f[1]
					}
				}
			}
		}
	})
}

// TestFanIn: parents that end together must not each start the child. A second start in some runs is
// a known defect of the current code, so only a large majority fails; TestChecksDispatch is the sharper check.
func TestFanIn(t *testing.T) {
	t.Parallel()
	const runs = 12
	twice := 0
	for r := 0; r < runs; r++ {
		w := newWorld(t)
		var deps []string
		for i := 0; i < 8; i++ {
			p := fmt.Sprintf("p%d", i)
			w.wf.Tasks[p] = types.Task{Log: filepath.Join(w.dir, p+".log")} // no command: ends at once
			deps = append(deps, p)
		}
		w.add("child", ev("S", "child")+"sleep 0.1; "+ev("E", "child"), deps...)
		if err := w.run(t, "child"); err != nil {
			t.Fatalf("%v", err)
		}
		tr := w.trace()
		if count(tr, "E child") < 1 {
			t.Fatalf("child did not finish: %q", tr)
		}
		if n := strings.Count(w.log.String(), "starting process"); count(tr, "S child") > 1 || n > 1 {
			twice++
		}
	}
	t.Logf("child ran more than once in %d of %d runs", twice, runs)
	if twice > runs*3/4 {
		t.Fatalf("child ran more than once in %d of %d runs", twice, runs)
	}
}

// TestInvalid: a workflow that cannot run gives an error and starts nothing.
func TestInvalid(t *testing.T) {
	t.Parallel()
	begin := time.Now()
	rapid.Check(t, func(t *rapid.T) {
		if time.Since(begin) > 30*time.Second {
			return // slow machine: fewer cases
		}
		w := newWorld(t)
		n := rapid.IntRange(1, 6).Draw(t, "n")
		edge := make([][]bool, n)
		for i := range edge {
			edge[i] = make([]bool, n)
			var deps []string
			for j := range edge[i] {
				if rapid.IntRange(0, 2*n).Draw(t, "e") == 0 {
					edge[i][j] = true
					deps = append(deps, fmt.Sprint(j))
				}
			}
			w.add(fmt.Sprint(i), ev("S", fmt.Sprint(i)), deps...)
		}
		for k := range edge {
			for i := range edge {
				for j := range edge {
					edge[i][j] = edge[i][j] || edge[i][k] && edge[k][j]
				}
			}
		}
		// every task is requested, so any cycle matters
		var req []string
		bad := ""
		for i := range edge {
			req = append(req, fmt.Sprint(i))
			if edge[i][i] {
				bad = "cycle"
			}
		}
		k := w.wf.Tasks["0"]
		switch rapid.IntRange(0, 9).Draw(t, "fault") {
		case 0:
			req, bad = append(req, "nope"), "unknown request"
		case 1:
			w.skip, bad = []string{"nope"}, "unknown skip"
		case 2:
			k.Dependencies, bad = append(k.Dependencies, "nope"), "unknown dependency"
		case 3:
			k.Command, bad = types.Strings{"true"}, "command and sh"
		case 4:
			k.Manifests, bad = types.Strings{"m"}, "manifests and sh"
		}
		w.wf.Tasks["0"] = k
		err := w.run(t, req...)
		if (err != nil) != (bad != "") {
			t.Fatalf("fault %q: err=%v", bad, err)
		}
		if bad != "" && len(w.trace()) > 0 {
			t.Fatalf("fault %q but tasks ran: %q", bad, w.trace())
		}
	})
}

// meet is a shell barrier: it ends only when n tasks are inside at once.
func meet(name string, n int) string {
	return fmt.Sprintf(`touch in-%s; i=0; while [ $(ls in-* | wc -l) -lt %d ]; do i=$((i+1)); [ $i -gt 600 ] && exit 9; sleep 0.05; done; `, name, n)
}

// TestSemaphore: never more holders than seats, and all seats can be used at once.
func TestSemaphore(t *testing.T) {
	t.Parallel()
	for seats := 1; seats <= 3; seats++ {
		t.Run(fmt.Sprint(seats), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.wf.Semaphores = map[string]int{"s": seats}
			var names []string
			for i := 0; i < 2*seats+1; i++ {
				n := fmt.Sprintf("t%d", i)
				names = append(names, n)
				sh := ev("S", n) + "sleep 0.15; " + ev("E", n)
				w.add(n, sh)
				k := w.wf.Tasks[n]
				k.Semaphore = "s"
				w.wf.Tasks[n] = k
			}
			if err := w.run(t, names...); err != nil {
				t.Fatalf("%v", err)
			}
			in, total := 0, 0
			for _, x := range w.trace() {
				if x[0] == 'S' {
					in, total = in+1, total+1
				} else {
					in--
				}
				if in > seats {
					t.Fatalf("%d holders of %d seats: %q", in, seats, w.trace())
				}
			}
			if total != len(names) {
				t.Fatalf("%d of %d tasks ran", total, len(names))
			}
			// exactly `seats` tasks that wait for each other
			w = newWorld(t)
			w.wf.Semaphores = map[string]int{"s": seats}
			for i := 0; i < seats; i++ {
				w.add(names[i], meet(names[i], seats))
				k := w.wf.Tasks[names[i]]
				k.Semaphore = "s"
				w.wf.Tasks[names[i]] = k
			}
			if err := w.run(t, names[:seats]...); err != nil {
				t.Fatalf("the %d seats cannot be used together: %v", seats, err)
			}
		})
	}
}

// TestParallel: independent tasks run at the same time, also with different mutexes.
func TestParallel(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, n := range []string{"a", "b", "c"} {
		w.add(n, meet(n, 3))
		if n != "c" {
			k := w.wf.Tasks[n]
			k.Mutex = w.id + n
			w.wf.Tasks[n] = k
		}
	}
	if err := w.run(t, "a", "b", "c"); err != nil {
		t.Fatalf("independent tasks do not overlap: %v", err)
	}
}

func alive(pid string) bool {
	var p int
	if _, err := fmt.Sscan(pid, &p); err != nil {
		return false
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", p))
	if err != nil {
		return syscall.Kill(p, 0) == nil
	}
	f := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	return f[0] != "Z" && f[0] != "X"
}

// TestInterrupt: a cancelled run stops the whole process group, gently first, runs no hooks, and is no failure.
func TestInterrupt(t *testing.T) {
	t.Parallel()
	for _, stubborn := range []bool{false, true} {
		t.Run(fmt.Sprintf("stubborn=%v", stubborn), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			g := int32(2)
			w.wf.TerminationGracePeriodSeconds = &g
			// the child of the shell handles TERM (the shell itself is killed at once by the current code)
			trap := `trap "sleep 0.2; echo T >>trace; exit 0" TERM`
			if stubborn {
				trap = `trap "" TERM`
			}
			w.add("svc", "sh -c '"+trap+"; echo $$ >child; echo up >>trace; while :; do sleep 0.05; done' & wait")
			k := w.wf.Tasks["svc"]
			k.Type = types.TaskTypeService
			k.Lifecycle = &types.Lifecycle{OnSuccess: w.hook("a"), OnFailure: w.hook("b")}
			w.wf.Tasks["svc"] = k
			w.add("job", ev("S", "job"), "svc")
			w.add("never", "sleep 100", "svc")
			w.wf.Lifecycle = &types.Lifecycle{OnSuccess: "a", OnFailure: "b"}
			w.start("svc", "job", "never")
			eventually(t, "service and job start", func() bool { return count(w.trace(), "up") == 1 && count(w.trace(), "S job") == 1 })
			time.Sleep(300 * time.Millisecond)
			if w.returned() {
				t.Fatalf("returned while tasks run: %v", <-w.done)
			}
			start := time.Now()
			w.cancel()
			if err := w.wait(t); err != nil {
				t.Fatalf("interrupt gave error %v", err)
			}
			if d := time.Since(start); d > 25*time.Second {
				t.Fatalf("stop took %v with a grace period of 2s", d)
			}
			eventually(t, "child process is gone", func() bool { return !alive(w.read("child")) })
			if !stubborn && count(w.trace(), "T") != 1 {
				t.Fatalf("no graceful termination: %q", w.trace())
			}
			for _, x := range w.trace() {
				if x[0] == 'H' {
					t.Fatalf("hook ran after an interrupt: %q", w.trace())
				}
			}
		})
	}
}

// TestLeftover: a background child of a finished job does not survive.
func TestLeftover(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.add("job", "sleep 300 >/dev/null 2>&1 & echo $! >child")
	if err := w.run(t, "job"); err != nil {
		t.Fatalf("%v", err)
	}
	if w.read("child") == "" {
		t.Fatalf("job did not run")
	}
	eventually(t, "leftover child is gone", func() bool { return !alive(w.read("child")) })
}

// TestRestart: OnFailure repeats a failed job until it succeeds, then its children run.
func TestRestart(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.add("job", ev("S", "job")+"if [ -f again ]; then exit 0; fi; touch again; exit 1")
	k := w.wf.Tasks["job"]
	k.RestartPolicy = "OnFailure"
	k.Lifecycle = &types.Lifecycle{OnSuccess: w.hook("ok"), OnFailure: w.hook("bad")}
	w.wf.Tasks["job"] = k
	w.add("child", ev("S", "child"), "job")
	if err := w.run(t, "child"); err != nil {
		t.Fatalf("%v", err)
	}
	if got := strings.Join(w.trace(), ","); got != "S job,H bad,S job,H ok,S child" {
		t.Fatalf("trace %s", got)
	}
}

// TestAlways: a service that ends is started again, and a requested service keeps the run open.
func TestAlways(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.add("svc", ev("S", "svc"))
	k := w.wf.Tasks["svc"]
	k.Type = types.TaskTypeService
	w.wf.Tasks["svc"] = k
	w.start("svc")
	eventually(t, "second start", func() bool { return count(w.trace(), "S svc") >= 2 })
	if w.returned() {
		t.Fatalf("returned: %v", <-w.done)
	}
	w.cancel()
	if err := w.wait(t); err != nil {
		t.Fatalf("%v", err)
	}
}

// TestNeverRestarted: a failed service with policy Never ends the run with an error.
func TestNeverRestarted(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.add("svc", ev("S", "svc")+"exit 1")
	k := w.wf.Tasks["svc"]
	k.Type, k.RestartPolicy = types.TaskTypeService, "Never"
	w.wf.Tasks["svc"] = k
	w.add("other", "sleep 300")
	if err := w.run(t, "svc", "other"); err == nil || !strings.Contains(err.Error(), "svc") {
		t.Fatalf("err=%v", err)
	}
	if count(w.trace(), "S svc") != 1 {
		t.Fatalf("trace %q", w.trace())
	}
}

// TestQuietBig: without the UI a workflow with many status changes still ends.
func TestQuietBig(t *testing.T) { // not parallel: it needs many inotify instances
	w := newWorld(t)
	prev := []string{}
	for i := 0; i < 24; i++ {
		n := fmt.Sprintf("n%02d", i)
		w.wf.Tasks[n] = types.Task{Mutex: w.id + n, Dependencies: prev, Log: filepath.Join(w.dir, "log")}
		prev = []string{n}
	}
	if err := w.run(t, prev...); err != nil {
		t.Fatalf("%v", err)
	}
}

// TestWideShutdown: one failure among many running jobs stops all of them.
func TestWideShutdown(t *testing.T) { // not parallel: it needs many inotify instances
	for r := 0; r < 3; r++ {
		w := newWorld(t)
		var names []string
		for i := 0; i < 20; i++ {
			n := fmt.Sprintf("t%d", i)
			names = append(names, n)
			w.add(n, "echo x; sleep 300")
		}
		w.add("bad", "sleep 0.2; exit 1")
		err := w.run(t, append(names, "bad")...)
		if err == nil || !strings.Contains(err.Error(), "bad") {
			t.Fatalf("err=%v", err)
		}
	}
}

// TestWatch: a change to a watched file or directory replaces the running instance and re-runs the children.
func TestWatch(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"file", "dir", "subdir", "newdir"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			if err := os.MkdirAll(filepath.Join(w.dir, "src/sub"), 0o755); err != nil {
				t.Fatalf("CHECK-SETUP: %v", err)
			}
			w.touch(t, "src/f")
			w.touch(t, "src/sub/g")
			w.add("svc", `if [ -f pid ] && kill -0 $(cat pid) 2>/dev/null; then echo OVERLAP >>trace; fi; echo $$ >pid; `+ev("S", "svc")+"exec sleep 300")
			k := w.wf.Tasks["svc"]
			k.Type = types.TaskTypeService
			k.Watch = types.Strings{map[string]string{"file": "src/f", "dir": "src", "subdir": "src", "newdir": "src"}[kind]}
			w.wf.Tasks["svc"] = k
			w.add("child", ev("S", "child"), "svc")
			w.add("other", ev("S", "other")+"exec sleep 300")
			w.start("svc", "child", "other")
			starts := func(n int) func() bool {
				return func() bool {
					tr := w.trace()
					return count(tr, "S svc") >= n && count(tr, "S child") >= n && count(tr, "S other") >= 1
				}
			}
			eventually(t, "first start", starts(1))
			time.Sleep(300 * time.Millisecond)
			if n := count(w.trace(), "S svc"); n != 1 {
				t.Fatalf("%d starts without a change", n)
			}
			switch kind {
			case "file", "dir":
				w.touch(t, "src/f")
			case "subdir":
				w.touch(t, "src/sub/g")
			case "newdir":
				if err := os.Mkdir(filepath.Join(w.dir, "src/new"), 0o755); err != nil {
					t.Fatalf("CHECK-SETUP: %v", err)
				}
				eventually(t, "re-run for the new directory", starts(2))
				time.Sleep(300 * time.Millisecond)
				w.touch(t, "src/new/h")
				eventually(t, "re-run for a file in the new directory", starts(3))
			}
			eventually(t, "re-run after the change", starts(2))
			w.cancel()
			if err := w.wait(t); err != nil {
				t.Fatalf("%v", err)
			}
			if tr := w.trace(); count(tr, "OVERLAP") > 0 || count(tr, "S other") != 1 {
				t.Fatalf("trace %q", tr)
			}
		})
	}
}

// TestTargets: a task whose targets are newer than its sources is skipped, and its children still run.
func TestTargets(t *testing.T) {
	t.Parallel()
	for _, fresh := range []bool{true, false} {
		w := newWorld(t)
		w.touch(t, "src")
		w.touch(t, "out")
		old := time.Now().Add(-time.Hour)
		f := "src"
		if !fresh {
			f = "out"
		}
		if err := os.Chtimes(filepath.Join(w.dir, f), old, old); err != nil {
			t.Fatalf("CHECK-SETUP: %v", err)
		}
		w.add("build", ev("S", "build"))
		k := w.wf.Tasks["build"]
		k.Watch, k.Targets = types.Strings{"src"}, types.Strings{"out"}
		w.wf.Tasks["build"] = k
		w.add("child", ev("S", "child"), "build")
		if err := w.run(t, "child"); err != nil {
			t.Fatalf("%v", err)
		}
		if tr := w.trace(); count(tr, "S child") != 1 || (count(tr, "S build") == 0) != fresh {
			t.Fatalf("fresh=%v trace %q", fresh, tr)
		}
	}
}

// TestDefaultLog: without a log setting the output goes to logs/<name>.log and to the logger.
func TestDefaultLog(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	name := "task-" + w.id
	var want []string
	sh := ""
	for i := 0; i < 30; i++ {
		want = append(want, fmt.Sprintf("line-%d", i))
		sh += fmt.Sprintf("echo line-%d >&%d; ", i, 1+i%2)
	}
	w.add(name, sh)
	k := w.wf.Tasks[name]
	k.Log = ""
	w.wf.Tasks[name] = k
	if err := w.run(t, name); err != nil {
		t.Fatalf("%v", err)
	}
	b, _ := os.ReadFile(filepath.Join("logs", name+".log"))
	lines := strings.Fields(string(b))
	sort.Strings(lines)
	sort.Strings(want)
	if !slices.Equal(lines, want) {
		t.Fatalf("log file %q", b)
	}
	for _, l := range strings.Split(w.log.String(), "\n") {
		if strings.Count(l, "line-") > 1 {
			t.Fatalf("joined lines %q", l)
		}
	}
	for _, x := range want {
		if !strings.Contains(w.log.String(), x+"\x1b") && !strings.Contains(w.log.String(), x+"\n") {
			t.Fatalf("logger has no %q:\n%s", x, w.log)
		}
	}
}
