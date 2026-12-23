//dir: internal

package internal

import (
	"bytes"
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// Two tasks watch the same file. One change must re-run both.
func TestC20TwoTasksWatchOneFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("shared", []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	task := func(file string) types.Task {
		return types.Task{Type: types.TaskTypeService, Sh: "echo x >> " + file + "; exec sleep 60", Watch: types.Strings{"shared"}}
	}
	wf := &types.Workflow{Tasks: types.Tasks{"a": task("a.runs"), "b": task("b.runs")}}
	out, _, stop := c20start(t, wf, "a", "b")
	defer stop()
	c20waitRuns(t, out, "a.runs", 1, 5*time.Second)
	c20waitRuns(t, out, "b.runs", 1, 5*time.Second)
	time.Sleep(300 * time.Millisecond)
	if err := os.WriteFile("shared", []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	c20waitRuns(t, out, "a.runs", 2, 3*time.Second)
	c20waitRuns(t, out, "b.runs", 2, 3*time.Second)
}

type c20buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c20buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c20buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c20start runs the tasks in a new directory. stop cancels the run and waits.
func c20start(t *testing.T, wf *types.Workflow, names ...string) (out *c20buf, done chan error, stop func()) {
	t.Helper()
	out = &c20buf{}
	ctx, cancel := context.WithCancel(context.Background())
	done = make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(out, "", 0), wf, names, nil)
	}()
	stop = func() {
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Fatalf("no shutdown\n%s", out)
		}
	}
	return out, done, stop
}

func c20runs(file string) int {
	data, _ := os.ReadFile(file)
	return strings.Count(string(data), "\n")
}

func c20waitRuns(t *testing.T, out *c20buf, file string, n int, d time.Duration) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if c20runs(file) >= n {
			return
		}
	}
	t.Fatalf("%s: got %d lines, want %d\n%s", file, c20runs(file), n, out)
}
