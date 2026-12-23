//dir: internal

package internal

import (
	"bytes"
	"context"
	"log"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// A service with a liveness probe exits with code 0 and is not restarted. It
// must stay succeeded while another task continues.
func TestC19ProbeAfterExit(t *testing.T) {
	t.Chdir(t.TempDir())
	port := c19port(t)
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc": {
			Sh:            "sleep 0.2",
			RestartPolicy: "Never",
			LivenessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: port}, InitialDelaySeconds: 2, PeriodSeconds: 1, FailureThreshold: 1},
		},
		"job": {Sh: "sleep 4; touch finished"},
	}}
	out, done, stop := c19start(t, wf, "svc", "job")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	case <-time.After(20 * time.Second):
		stop()
		t.Fatalf("kit did not exit\n%s", out)
	}
	if _, err := os.Stat("finished"); err != nil {
		t.Fatalf("the job did not complete\n%s", out)
	}
}

type c19buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c19buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c19buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c19start runs the tasks in a new directory. stop cancels the run and waits.
func c19start(t *testing.T, wf *types.Workflow, names ...string) (out *c19buf, done chan error, stop func()) {
	t.Helper()
	out = &c19buf{}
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

func c19port(t *testing.T) uint16 {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return uint16(l.Addr().(*net.TCPAddr).Port)
}
