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

type c09Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c09Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c09Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c09Start runs the workflow in the background. The channel gets its result.
func c09Start(t *testing.T, tasks types.Tasks, names ...string) (*c09Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c09Log{}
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

func c09Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c09Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c09Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC09EachParentRerunReachesChild(t *testing.T) {
	t.Chdir(t.TempDir())
	c09Write(t, "a.txt", "a1")
	c09Write(t, "b.txt", "b1")
	c09Start(t, types.Tasks{
		"a":    {Watch: types.Strings{"a.txt"}, Sh: "cp a.txt a.out"},
		"b":    {Watch: types.Strings{"b.txt"}, Sh: "cp b.txt b.out"},
		"c":    {Dependencies: types.Strings{"a", "b"}, Sh: "echo $(cat a.out) $(cat b.out) > out.txt"},
		"keep": {Sh: "sleep 60"},
	}, "c", "keep")
	c09Wait(t, "first run of c", 10*time.Second, func() bool { return c09Read("out.txt") == "a1 b1" })
	time.Sleep(200 * time.Millisecond)
	c09Write(t, "a.txt", "a2")
	c09Wait(t, "run of c for a", 10*time.Second, func() bool { return c09Read("out.txt") == "a2 b1" })
	time.Sleep(200 * time.Millisecond)
	c09Write(t, "b.txt", "b2")
	c09Wait(t, "c did not run again after its dependency b", 3*time.Second, func() bool { return c09Read("out.txt") == "a2 b2" })
}
