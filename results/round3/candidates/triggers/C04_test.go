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

type c04Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c04Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c04Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c04Start runs the workflow in the background. The channel gets its result.
func c04Start(t *testing.T, tasks types.Tasks, names ...string) (*c04Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c04Log{}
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

func c04Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c04Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c04Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC04DependentRunsAgainAfterServiceRestart(t *testing.T) {
	t.Chdir(t.TempDir())
	c04Write(t, "conf.txt", "1")
	c04Start(t, types.Tasks{
		"svc":  {Type: types.TaskTypeService, Watch: types.Strings{"conf.txt"}, Sh: "echo up >> svc.log; exec sleep 60"},
		"seed": {Dependencies: types.Strings{"svc"}, Sh: "echo run >> seed.log"},
		"keep": {Sh: "sleep 60"},
	}, "seed", "keep")
	c04Wait(t, "first seed", 10*time.Second, func() bool { return c04Read("seed.log") == "run" && c04Read("svc.log") == "up" })
	time.Sleep(100 * time.Millisecond)
	c04Write(t, "conf.txt", "2")
	c04Wait(t, "service restarts", 10*time.Second, func() bool { return c04Read("svc.log") == "up up" })
	c04Wait(t, "seed did not run again after the service it depends on came up again", 3*time.Second, func() bool {
		return strings.HasPrefix(c04Read("seed.log"), "run run")
	})
}
