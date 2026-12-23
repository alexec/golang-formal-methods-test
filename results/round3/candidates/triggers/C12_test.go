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

// A directory is created, another file is created directly after it, and later
// a file is written in the new directory. That write must re-run the task.
func TestC12WriteInNewDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("src", 0o755); err != nil {
		t.Fatal(err)
	}
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc": {Type: types.TaskTypeService, Sh: "echo x >> runs; exec sleep 60", Watch: types.Strings{"src"}},
	}}
	out, _, stop := c12start(t, wf, "svc")
	defer stop()
	c12waitRuns(t, out, "runs", 1, 5*time.Second)

	if err := os.Mkdir("src/pkg", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("src/a.txt", []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	c12waitRuns(t, out, "runs", 2, 5*time.Second)
	time.Sleep(500 * time.Millisecond)

	n := c12runs("runs")
	if err := os.WriteFile("src/pkg/b.txt", []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	c12waitRuns(t, out, "runs", n+1, 3*time.Second)
}

type c12buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c12buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c12buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c12start runs the tasks in a new directory. stop cancels the run and waits.
func c12start(t *testing.T, wf *types.Workflow, names ...string) (out *c12buf, done chan error, stop func()) {
	t.Helper()
	out = &c12buf{}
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

func c12runs(file string) int {
	data, _ := os.ReadFile(file)
	return strings.Count(string(data), "\n")
}

func c12waitRuns(t *testing.T, out *c12buf, file string, n int, d time.Duration) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if c12runs(file) >= n {
			return
		}
	}
	t.Fatalf("%s: got %d lines, want %d\n%s", file, c12runs(file), n, out)
}
