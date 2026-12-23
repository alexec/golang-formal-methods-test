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

type c01Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c01Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c01Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c01Start runs the workflow in the background. The channel gets its result.
func c01Start(t *testing.T, tasks types.Tasks, names ...string) (*c01Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c01Log{}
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

func c01Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c01Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c01Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC01ExitWaitsForRerunOfRequestedTask(t *testing.T) {
	t.Chdir(t.TempDir())
	c01Write(t, "in.txt", "1")
	out, done := c01Start(t, types.Tasks{
		"a": {Watch: types.Strings{"in.txt"}, Sh: "n=$(cat in.txt); if [ \"$n\" = 2 ]; then touch second; sleep 0.7; fi; echo $n > out.txt"},
		"b": {Sh: "while [ ! -e go ]; do sleep 0.02; done"},
	}, "a", "b")
	c01Wait(t, "first run of a", 10*time.Second, func() bool { return out.has("[a] (succeeded)") })
	time.Sleep(100 * time.Millisecond)
	c01Write(t, "in.txt", "2")
	c01Wait(t, "second run of a", 10*time.Second, func() bool { return c01Read("second") == "" && c01Exists("second") })
	c01Write(t, "go", "")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("kit did not exit")
	}
	if got := c01Read("out.txt"); got != "2" {
		t.Fatalf("kit exited while requested task a was running again: out.txt = %q, want 2", got)
	}
}

func c01Exists(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}
