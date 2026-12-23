//dir: internal

package internal

import (
	"bytes"
	"context"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// A service never opens its port. After the failure threshold, kit must report
// it and stop the process.
func TestC17NeverReady(t *testing.T) {
	t.Chdir(t.TempDir())
	port := c17port(t)
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc": {
			Sh:             "echo $$ > pid; exec sleep 60",
			Ports:          types.Ports{{ContainerPort: port}},
			ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: port}, PeriodSeconds: 1, FailureThreshold: 2},
		},
	}}
	out, _, stop := c17start(t, wf, "svc")
	defer stop()
	for end := time.Now().Add(4500 * time.Millisecond); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		data, _ := os.ReadFile("pid")
		pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
		if err == nil && syscall.Kill(pid, 0) != nil && strings.Contains(out.String(), "readiness probe failed") {
			return
		}
	}
	t.Fatalf("the service that never became ready still starts\n%s", out)
}

type c17buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c17buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c17buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c17start runs the tasks in a new directory. stop cancels the run and waits.
func c17start(t *testing.T, wf *types.Workflow, names ...string) (out *c17buf, done chan error, stop func()) {
	t.Helper()
	out = &c17buf{}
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

func c17port(t *testing.T) uint16 {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return uint16(l.Addr().(*net.TCPAddr).Port)
}
