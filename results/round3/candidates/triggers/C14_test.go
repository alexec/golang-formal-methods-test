//dir: internal

package internal

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// A service is re-run by a file change before the first liveness probe. The
// probe of the old run must not judge the new run, which is still booting.
func TestC14ProbeOfOldRun(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("conf", []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	port := c14port(t)
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc": {
			Sh:            "echo x >> runs; exec sleep 60",
			Watch:         types.Strings{"conf"},
			RestartPolicy: "Never",
			LivenessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: port}, InitialDelaySeconds: 2, PeriodSeconds: 1, FailureThreshold: 1},
		},
		"keep": {Sh: "sleep 60"},
	}}
	begin := time.Now()
	out, done, stop := c14start(t, wf, "svc", "keep")
	c14waitRuns(t, out, "runs", 1, 5*time.Second)
	time.Sleep(time.Until(begin.Add(900 * time.Millisecond)))
	if err := os.WriteFile("conf", []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	c14waitRuns(t, out, "runs", 2, 5*time.Second)
	// the new run listens 1.5s after its start, before its first probe at 2s
	time.Sleep(1500 * time.Millisecond)
	l := c14listen(t, port)
	defer l.Close()
	select {
	case err := <-done:
		t.Fatalf("kit stopped, but the service is healthy: %v\n%s", err, out)
	case <-time.After(1200 * time.Millisecond):
	}
	stop()
	if strings.Contains(out.String(), "liveness probe failed") {
		t.Fatalf("the healthy run was reported as failed\n%s", out)
	}
}

type c14buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c14buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c14buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c14start runs the tasks in a new directory. stop cancels the run and waits.
func c14start(t *testing.T, wf *types.Workflow, names ...string) (out *c14buf, done chan error, stop func()) {
	t.Helper()
	out = &c14buf{}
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

func c14runs(file string) int {
	data, _ := os.ReadFile(file)
	return strings.Count(string(data), "\n")
}

func c14waitRuns(t *testing.T, out *c14buf, file string, n int, d time.Duration) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if c14runs(file) >= n {
			return
		}
	}
	t.Fatalf("%s: got %d lines, want %d\n%s", file, c14runs(file), n, out)
}

func c14port(t *testing.T) uint16 {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return uint16(l.Addr().(*net.TCPAddr).Port)
}

func c14listen(t *testing.T, port uint16) net.Listener {
	l, err := net.Listen("tcp", fmt.Sprintf("localhost:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return l
}
