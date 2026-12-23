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

type c08Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c08Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c08Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c08Start runs the workflow in the background. The channel gets its result.
func c08Start(t *testing.T, tasks types.Tasks, names ...string) (*c08Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c08Log{}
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

func c08Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c08Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c08Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC08ChangeAfterBlockedChangeIsSeen(t *testing.T) {
	t.Chdir(t.TempDir())
	c08Write(t, "p.txt", "1")
	c08Write(t, "c.txt", "1")
	out, _ := c08Start(t, types.Tasks{
		"p":    {Watch: types.Strings{"p.txt"}, Sh: "if [ $(cat p.txt) = 2 ]; then touch busy; while [ ! -e go ]; do sleep 0.02; done; fi"},
		"c":    {Dependencies: types.Strings{"p"}, Watch: types.Strings{"c.txt"}, Sh: "cat c.txt > out.txt"},
		"keep": {Sh: "sleep 60"},
	}, "c", "keep")
	c08Wait(t, "first run of c", 10*time.Second, func() bool { return c08Read("out.txt") == "1" })
	time.Sleep(100 * time.Millisecond)
	c08Write(t, "p.txt", "2")
	c08Wait(t, "second run of p", 10*time.Second, func() bool { _, err := os.Stat("busy"); return err == nil })
	c08Write(t, "c.txt", "2")
	c08Wait(t, "change of c is blocked", 10*time.Second, func() bool { return out.has("task \"c\" is blocked by \"p\" (running)") })
	c08Write(t, "go", "")
	c08Wait(t, "second run of c", 10*time.Second, func() bool { return c08Read("out.txt") == "2" })
	time.Sleep(200 * time.Millisecond)
	c08Write(t, "c.txt", "3")
	c08Wait(t, "c did not run again after its file changed", 3*time.Second, func() bool { return c08Read("out.txt") == "3" })
}
