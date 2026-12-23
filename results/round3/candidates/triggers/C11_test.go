//dir: internal

package internal

import (
	"bytes"
	"context"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// A task waits for a mutex longer than its stalled timeout, starts, and then
// hangs without output. It must be reported as stalled.
func TestC11StallAfterMutexWait(t *testing.T) {
	t.Chdir(t.TempDir())
	timeout := &metav1.Duration{Duration: 500 * time.Millisecond}
	wf := &types.Workflow{Tasks: types.Tasks{
		"first": {Sh: "touch first.started; sleep 1.5", Mutex: "c11"},
		"wait":  {Sh: "while [ ! -e first.started ]; do sleep 0.02; done"},
		"hang":  {Sh: "sleep 30", Mutex: "c11", StalledTimeout: timeout, Dependencies: types.Strings{"wait"}},
	}}
	out, _, stop := c11start(t, wf, "first", "hang")
	defer stop()
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if strings.Contains(out.String(), "[hang] no output for 500ms or more while running") {
			return
		}
	}
	t.Fatalf("the silent task was not reported as stalled\n%s", out)
}

type c11buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c11buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c11buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c11start runs the tasks in a new directory. stop cancels the run and waits.
func c11start(t *testing.T, wf *types.Workflow, names ...string) (out *c11buf, done chan error, stop func()) {
	t.Helper()
	out = &c11buf{}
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
