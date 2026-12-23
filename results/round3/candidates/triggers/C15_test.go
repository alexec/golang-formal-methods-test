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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// A service stalls while it starts, becomes ready, and then writes output. It
// must still be running.
func TestC15OutputAfterStalledStart(t *testing.T) {
	t.Chdir(t.TempDir())
	port := c15port(t)
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc": {
			Sh:             "while [ ! -e say ]; do sleep 0.05; done; echo hello; sleep 0.3; echo again; exec sleep 60",
			Type:           types.TaskTypeService,
			Ports:          types.Ports{{ContainerPort: port}},
			StalledTimeout: &metav1.Duration{Duration: 700 * time.Millisecond},
			ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: port}, PeriodSeconds: 1},
		},
	}}
	out, _, stop := c15start(t, wf, "svc")
	defer stop()
	wait := func(s string) {
		t.Helper()
		for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if strings.Contains(out.String(), s) {
				return
			}
		}
		t.Fatalf("no %q\n%s", s, out)
	}
	wait("no output for 700ms or more while starting")
	l := c15listen(t, port)
	defer l.Close()
	wait("readiness probe succeeded")
	if err := os.WriteFile("say", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	wait("again")
	if !strings.Contains(out.String(), "[svc] (running)  again") {
		t.Fatalf("the ready service is not running\n%s", out)
	}
}

type c15buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c15buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c15buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c15start runs the tasks in a new directory. stop cancels the run and waits.
func c15start(t *testing.T, wf *types.Workflow, names ...string) (out *c15buf, done chan error, stop func()) {
	t.Helper()
	out = &c15buf{}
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

func c15port(t *testing.T) uint16 {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return uint16(l.Addr().(*net.TCPAddr).Port)
}

func c15listen(t *testing.T, port uint16) net.Listener {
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
