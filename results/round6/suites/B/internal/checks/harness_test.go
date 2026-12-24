// Package checks holds black-box checks of the workflow engine. They use only
// the exported API, real processes and local sockets.
package checks

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal"
	"github.com/kitproj/kit/internal/types"
)

// patience bounds every wait for something that must happen. It is long
// because the machine can be loaded; a passing check never waits this long.
const patience = 40 * time.Second

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kitchecks")
	if err != nil {
		panic(err)
	}
	if err := os.Chdir(dir); err != nil { // the engine creates ./logs
		panic(err)
	}
	_ = os.Setenv("PWD", dir)
	_ = os.Setenv("CHECK_INHERITED", "inherited")
	_ = os.Setenv("CHECK_OVERRIDE", "inherited")
	_ = os.Setenv("HOME", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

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

var portMu sync.Mutex
var portsUsed = map[int]bool{}

// freePort picks a port below the ephemeral range, so that no outgoing
// connection of a parallel check can take it.
func freePort(t *testing.T) int {
	portMu.Lock()
	defer portMu.Unlock()
	for i := 0; i < 1000; i++ {
		p := 15000 + rand.Intn(15000)
		if portsUsed[p] {
			continue
		}
		l, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", p))
		if err != nil {
			continue
		}
		l.Close()
		portsUsed[p] = true
		return p
	}
	t.Fatal("no free port")
	return 0
}

// env is one run of the engine, with a directory of its own.
type env struct {
	t      *testing.T
	dir    string
	out    *syncBuf
	cancel context.CancelFunc
	done   chan struct{}
	err    error
	port   int
	skip   []string
}

func newEnv(t *testing.T) *env {
	t.Parallel()
	return &env{t: t, dir: t.TempDir(), out: &syncBuf{}, done: make(chan struct{})}
}

// uniq makes a task name that no other check uses (logs/NAME.log is shared).
func (e *env) uniq(n string) string {
	return strings.ReplaceAll(strings.TrimPrefix(e.t.Name(), "Test"), "/", "_") + "-" + n
}

func (e *env) path(n string) string { return filepath.Join(e.dir, n) }

// sh is a task with a shell script that runs in the directory of the check.
func (e *env) sh(script string, deps ...string) types.Task {
	return types.Task{Sh: script, WorkingDir: e.dir, Dependencies: deps}
}

func one() *int32 { x := int32(1); return &x }

func (e *env) start(tasks types.Tasks, names ...string) {
	e.startWf(&types.Workflow{Tasks: tasks, TerminationGracePeriodSeconds: one()}, names...)
}

func (e *env) startWf(wf *types.Workflow, names ...string) {
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	logger := log.New(e.out, "", 0)
	go func() {
		defer close(e.done)
		// The engine needs one inotify instance for each task, and all jobs on
		// the machine share a small number of them. This error comes before
		// any task starts, so the check can try again.
		for deadline := time.Now().Add(patience); ; time.Sleep(200 * time.Millisecond) {
			e.err = internal.RunSubgraph(ctx, cancel, e.port, false, logger, wf, names, e.skip)
			if e.err == nil || !strings.Contains(e.err.Error(), "too many open files") || time.Now().After(deadline) {
				return
			}
		}
	}()
	e.t.Cleanup(func() {
		cancel()
		select {
		case <-e.done:
		case <-time.After(patience):
			e.t.Errorf("the engine did not stop after cancel")
		}
		if e.t.Failed() {
			e.t.Logf("trace: %q\noutput:\n%s", e.trace(), e.out.String())
		}
	})
}

// wait waits for the engine to return.
func (e *env) wait() error {
	e.t.Helper()
	select {
	case <-e.done:
		return e.err
	case <-time.After(patience):
		e.t.Fatalf("the engine did not return")
		return nil
	}
}

func (e *env) running() bool {
	select {
	case <-e.done:
		return false
	default:
		return true
	}
}

func (e *env) until(what string, f func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(patience)
	for !f() {
		if e.done != nil && !e.running() {
			if f() { // it became true just before the engine returned
				return
			}
			e.t.Fatalf("the engine returned (%v) before: %s", e.err, what)
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// trace returns the lines that the scripts appended to ./trace.
func (e *env) trace() []string {
	b, _ := os.ReadFile(e.path("trace"))
	return strings.Fields(string(b))
}

func (e *env) count(s string) int {
	n := 0
	for _, l := range e.trace() {
		if l == s {
			n++
		}
	}
	return n
}

// wantRuns allows more than one run. A task whose parents finish at nearly the
// same time can run twice in the current code (see REPORT.md).
func (e *env) wantRuns(s string, most int) {
	e.t.Helper()
	if got := e.count(s); got < 1 || got > most {
		e.t.Errorf("%q occurs %d times in the trace, want 1 to %d", s, got, most)
	}
}

func (e *env) index(s string) int {
	for i, l := range e.trace() {
		if l == s {
			return i
		}
	}
	return -1
}

func (e *env) untilTrace(s string, n int) {
	e.t.Helper()
	e.until(fmt.Sprintf("%d of %q in the trace", n, s), func() bool { return e.count(s) >= n })
}

func (e *env) wantCount(s string, n int) {
	e.t.Helper()
	if got := e.count(s); got != n {
		e.t.Errorf("%q occurs %d times in the trace, want %d", s, got, n)
	}
}

// wantOrder checks that every item is present and that they come in order.
func (e *env) wantOrder(items ...string) {
	e.t.Helper()
	last := -1
	for _, s := range items {
		i := e.index(s)
		if i < 0 || i < last {
			e.t.Errorf("want order %v, trace is %v", items, e.trace())
			return
		}
		last = i
	}
}

func (e *env) write(name, content string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(e.path(name)), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(e.path(name), []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) read(name string) string {
	b, _ := os.ReadFile(e.path(name))
	return string(b)
}

func (e *env) pid(name string) int {
	e.t.Helper()
	pid := 0
	e.until("pid in "+name, func() bool {
		s := e.read(name)
		if !strings.HasSuffix(s, "\n") {
			return false
		}
		pid, _ = strconv.Atoi(strings.TrimSpace(s))
		return pid > 0
	})
	return pid
}

// alive tells if the process runs; a zombie does not count as alive.
func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return !os.IsNotExist(err)
	}
	s := string(b)
	i := strings.LastIndex(s, ")")
	return i < 0 || !strings.HasPrefix(s[i+1:], " Z")
}

// maxOverlap reads "+x" / "-x" lines and returns the most that ran together.
func (e *env) maxOverlap() int {
	n, most := 0, 0
	for _, l := range e.trace() {
		if l[0] == '+' {
			n++
		} else if l[0] == '-' {
			n--
		}
		most = max(most, n)
	}
	return most
}

var _ io.Writer = &syncBuf{}
