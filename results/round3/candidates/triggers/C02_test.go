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

type c02Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c02Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c02Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c02Start runs the workflow in the background. The channel gets its result.
func c02Start(t *testing.T, tasks types.Tasks, names ...string) (*c02Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c02Log{}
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

func c02Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c02Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c02Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC02NewestVersionIsDeployedLast(t *testing.T) {
	t.Chdir(t.TempDir())
	c02Write(t, "in.txt", "1")
	c02Start(t, types.Tasks{
		"a":      {Watch: types.Strings{"in.txt"}, Sh: "cp in.txt built.txt", Lifecycle: &types.Lifecycle{OnSuccess: "deploy"}},
		"deploy": {Sh: "v=$(cat built.txt); echo start$v >> hook.log; if [ \"$v\" = 1 ]; then sleep 1; fi; echo $v > deployed.txt; echo end$v >> hook.log"},
		"keep":   {Sh: "sleep 60"},
	}, "a", "keep")
	c02Wait(t, "first deploy", 10*time.Second, func() bool { return strings.Contains(c02Read("hook.log"), "start1") })
	c02Write(t, "in.txt", "2")
	c02Wait(t, "both deploys", 10*time.Second, func() bool {
		s := c02Read("hook.log")
		return strings.Contains(s, "end1") && strings.Contains(s, "end2")
	})
	if got := c02Read("deployed.txt"); got != "2" {
		t.Fatalf("deployed version is %q, want 2 (hooks: %s)", got, c02Read("hook.log"))
	}
}
