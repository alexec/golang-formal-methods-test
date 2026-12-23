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

type c05Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c05Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c05Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c05Start runs the workflow in the background. The channel gets its result.
func c05Start(t *testing.T, tasks types.Tasks, names ...string) (*c05Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c05Log{}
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

func c05Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c05Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c05Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC05TaskWaitsForRerunOfIndirectDependency(t *testing.T) {
	t.Chdir(t.TempDir())
	c05Write(t, "a.txt", "1")
	c05Write(t, "c.txt", "1")
	c05Start(t, types.Tasks{
		"a":    {Watch: types.Strings{"a.txt"}, Sh: "touch busy; if [ $(cat a.txt) = 2 ]; then while [ ! -e go ]; do sleep 0.02; done; fi; rm busy"},
		"b":    {Dependencies: types.Strings{"a"}, Sh: "true"},
		"c":    {Dependencies: types.Strings{"a", "b"}, Watch: types.Strings{"c.txt"}, Sh: "if [ -e busy ]; then echo busy >> c.log; else echo ok >> c.log; fi"},
		"keep": {Sh: "sleep 60"},
	}, "c", "keep")
	c05Wait(t, "first run of c", 10*time.Second, func() bool { return c05Read("c.log") == "ok" })
	time.Sleep(100 * time.Millisecond)
	c05Write(t, "a.txt", "2")
	c05Wait(t, "second run of a", 10*time.Second, func() bool { _, err := os.Stat("busy"); return err == nil })
	c05Write(t, "c.txt", "2")
	time.Sleep(600 * time.Millisecond)
	c05Write(t, "go", "")
	c05Wait(t, "second run of c", 10*time.Second, func() bool {
		return strings.Contains(c05Read("c.log"), "ok ok") || strings.Contains(c05Read("c.log"), "busy")
	})
	if got := c05Read("c.log"); strings.Contains(got, "busy") {
		t.Fatalf("c ran while its dependency a was running: %s", got)
	}
}
