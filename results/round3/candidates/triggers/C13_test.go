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

// A job fails, a file change re-runs it during the back-off, and the new run
// succeeds. The job must not run a third time.
func TestC13RestartAfterNewerRun(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("input", []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	wf := &types.Workflow{Tasks: types.Tasks{
		"job":  {Sh: "echo x >> runs; grep -q good input", Watch: types.Strings{"input"}, RestartPolicy: "OnFailure"},
		"keep": {Sh: "sleep 60"},
	}}
	out, _, stop := c13start(t, wf, "job", "keep")
	defer stop()
	c13waitRuns(t, out, "runs", 1, 5*time.Second)
	time.Sleep(500 * time.Millisecond)
	if err := os.WriteFile("input", []byte("good"), 0o644); err != nil {
		t.Fatal(err)
	}
	c13waitRuns(t, out, "runs", 2, 2*time.Second)
	time.Sleep(4 * time.Second)
	if n := c13runs("runs"); n != 2 {
		t.Fatalf("the job ran %d times, want 2\n%s", n, out)
	}
}

type c13buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c13buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c13buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c13start runs the tasks in a new directory. stop cancels the run and waits.
func c13start(t *testing.T, wf *types.Workflow, names ...string) (out *c13buf, done chan error, stop func()) {
	t.Helper()
	out = &c13buf{}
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

func c13runs(file string) int {
	data, _ := os.ReadFile(file)
	return strings.Count(string(data), "\n")
}

func c13waitRuns(t *testing.T, out *c13buf, file string, n int, d time.Duration) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if c13runs(file) >= n {
			return
		}
	}
	t.Fatalf("%s: got %d lines, want %d\n%s", file, c13runs(file), n, out)
}
