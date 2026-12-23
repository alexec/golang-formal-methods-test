//dir: internal

package internal

import (
	"bytes"
	"context"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// The configuration changes while the service that read it is still starting.
// The service must run again with the new file.
func TestC18ChangeWhileStarting(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("conf", []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	port := c18port(t)
	wf := &types.Workflow{Tasks: types.Tasks{
		"svc": {
			Sh:    "cat conf >> used; exec sleep 60",
			Watch: types.Strings{"conf"},
			Ports: types.Ports{{ContainerPort: port}},
		},
	}}
	out, _, stop := c18start(t, wf, "svc")
	defer stop()
	used := func() string {
		data, _ := os.ReadFile("used")
		return string(data)
	}
	for end := time.Now().Add(5 * time.Second); used() != "old\n"; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the service did not start\n%s", out)
		}
	}
	if err := os.WriteFile("conf", []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if strings.HasSuffix(used(), "new\n") {
			return
		}
	}
	t.Fatalf("the service still uses the old file\n%s", out)
}

type c18buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *c18buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *c18buf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// c18start runs the tasks in a new directory. stop cancels the run and waits.
func c18start(t *testing.T, wf *types.Workflow, names ...string) (out *c18buf, done chan error, stop func()) {
	t.Helper()
	out = &c18buf{}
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

func c18port(t *testing.T) uint16 {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return uint16(l.Addr().(*net.TCPAddr).Port)
}
