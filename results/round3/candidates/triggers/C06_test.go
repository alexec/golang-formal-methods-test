// dir: internal
package internal

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

type c06Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c06Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c06Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c06Start runs the workflow in the background. The channel gets its result.
func c06Start(t *testing.T, tasks types.Tasks, names ...string) (*c06Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c06Log{}
	done := make(chan error, 1)
	ended := make(chan struct{})
	grace := int32(0)
	wf := &types.Workflow{Tasks: tasks, TerminationGracePeriodSeconds: &grace}
	go func() {
		defer close(ended)
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(out, "", 0), wf, names, nil)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-ended:
		case <-time.After(time.Second):
		}
	})
	return out, done
}

func c06Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c06Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c06Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC06WideGraphCompletes(t *testing.T) {
	t.Chdir(t.TempDir())
	if os.Getenv("C06_CHILD") == "" {
		// a separate process, because a hung run cannot be stopped from here
		for i := 0; i < 4; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestC06WideGraphCompletes$", "-test.count=1")
			cmd.Env = append(os.Environ(), "C06_CHILD=1")
			out, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatal("kit hangs: a graph of tasks that do nothing did not complete")
			}
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
		return
	}
	// every test depends on every build
	tasks := types.Tasks{}
	var builds, names []string
	for i := 0; i < 8; i++ {
		name := fmt.Sprintf("build%d", i)
		tasks[name] = types.Task{Log: "/dev/null"}
		builds = append(builds, name)
	}
	for i := 0; i < 40; i++ {
		name := fmt.Sprintf("test%d", i)
		tasks[name] = types.Task{Log: "/dev/null", Dependencies: builds}
		names = append(names, name)
	}
	_, done := c06Start(t, tasks, names...)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
