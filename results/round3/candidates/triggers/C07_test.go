// dir: internal
package internal

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

type c07Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c07Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c07Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c07Start runs the workflow in the background. The channel gets its result.
func c07Start(t *testing.T, tasks types.Tasks, names ...string) (*c07Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c07Log{}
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

func c07Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c07Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c07Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC07HookSharesMutexWithTask(t *testing.T) {
	t.Chdir(t.TempDir())
	key := fmt.Sprintf("C07-%d", time.Now().UnixNano())
	_, done := c07Start(t, types.Tasks{
		"build":  {Mutex: key, Sh: "true", Lifecycle: &types.Lifecycle{OnSuccess: "report"}},
		"report": {Mutex: key, Sh: "touch reported"},
	}, "build")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("kit hangs after the task succeeded")
	}
	if _, err := os.Stat("reported"); err != nil {
		t.Fatal("the hook did not run")
	}
}
