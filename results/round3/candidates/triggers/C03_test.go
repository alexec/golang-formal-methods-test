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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type c03Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *c03Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *c03Log) has(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

// c03Start runs the workflow in the background. The channel gets its result.
func c03Start(t *testing.T, tasks types.Tasks, names ...string) (*c03Log, chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	out := &c03Log{}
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

func c03Write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func c03Read(name string) string {
	data, _ := os.ReadFile(name)
	return strings.Join(strings.Fields(string(data)), " ")
}

func c03Wait(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func TestC03SilentTaskIsReportedStalledAfterSlowDependency(t *testing.T) {
	t.Chdir(t.TempDir())
	out, _ := c03Start(t, types.Tasks{
		"slow":  {Sh: "sleep 1"},
		"child": {Dependencies: types.Strings{"slow"}, StalledTimeout: &metav1.Duration{Duration: 500 * time.Millisecond}, Sh: "touch started; sleep 60"},
	}, "child")
	c03Wait(t, "child starts", 10*time.Second, func() bool { _, err := os.Stat("started"); return err == nil })
	c03Wait(t, "child is silent for longer than its stalled timeout but is not reported as stalled", 3*time.Second, func() bool {
		return out.has("[child] no output for")
	})
}
