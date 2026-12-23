// dir: internal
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

type c10Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c10Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c10Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c10Start runs the workflow in the background. The channel gets its result.
func c10Start(t *testing.T, tasks types.Tasks, names ...string) (*c10Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c10Log{}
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

func c10Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c10Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c10Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC10EveryTaskThatWatchesFileRunsAgain(t *testing.T) {
	t.Chdir(t.TempDir())
	c10Write(t, "src.txt", "1")
	c10Start(t, types.Tasks{
		"a":    {Watch: types.Strings{"src.txt"}, Sh: "cp src.txt a.out"},
		"b":    {Watch: types.Strings{"src.txt"}, Sh: "cp src.txt b.out"},
		"keep": {Sh: "sleep 60"},
	}, "a", "b", "keep")
	c10Wait(t, "first runs", 10*time.Second, func() bool { return c10Read("a.out") == "1" && c10Read("b.out") == "1" })
	time.Sleep(200 * time.Millisecond)
	c10Write(t, "src.txt", "2")
	c10Wait(t, "not every task that watches src.txt ran again", 3*time.Second, func() bool {
		return c10Read("a.out") == "2" && c10Read("b.out") == "2"
	})
}
