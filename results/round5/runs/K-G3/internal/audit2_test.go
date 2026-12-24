package internal

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	"sigs.k8s.io/yaml"
)

// control for the watcher tests: a plain write to a watched dir and file restarts the task
func TestControlWatch(t *testing.T) {
	for _, w := range []string{"src", "src/a"} {
		watchDir(t)
		e := start(t, fmt.Sprintf(`{tasks: {w: {type: Service, sh: "echo w >> trace; sleep 60", watch: [%s], targets: [src/out]}}}`, w), "w")
		e.wait(time.Second)
		write(t, "src/a", "2")
		e.wait(1500 * time.Millisecond)
		if n := count("trace", "w"); n != 2 {
			t.Errorf("watch %s: started %d", w, n)
		}
		e.cancel()
		e.wait(5 * time.Second)
	}
}

// no hook, no injected delay: replays the SPIN trails of dispatch.pml and node.pml
func TestAuditDiamondStress(t *testing.T) {
	tmp(t)
	double, failed := 0, 0
	var ex string
	for i := 0; i < 5000; i++ {
		wf := &types.Workflow{}
		yaml.Unmarshal([]byte(`{semaphores: {m: 1}, tasks: {a: {}, b: {}, c: {semaphore: m, dependencies: [a, b]}}}`), wf)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		out := &syncBuf{}
		err := RunSubgraph(ctx, cancel, 0, false, log.New(out, "", 0), wf, []string{"c"}, nil)
		cancel()
		s := out.String()
		if strings.Count(s, "acquired semaphore") > 1 {
			double++
		}
		if err != nil {
			failed++
			ex = err.Error() + "\n" + s
		}
	}
	if double+failed > 0 {
		t.Errorf("5000 runs: child ran twice in %d, workflow of no-op tasks failed in %d\n%s", double, failed, ex)
	}
}

func TestAuditPortInUse(t *testing.T) {
	if p := os.Getenv("AUDIT_PORT"); p != "" {
		tmp(t)
		var port int
		fmt.Sscan(p, &port)
		wf := &types.Workflow{}
		yaml.Unmarshal([]byte(`{tasks: {s: {type: Service, sh: "echo $$ > `+os.Getenv("AUDIT_PID")+`; sleep 15"}}}`), wf)
		ctx, cancel := context.WithCancel(context.Background())
		RunSubgraph(ctx, cancel, port, false, log.New(io.Discard, "", 0), wf, []string{"s"}, nil)
		return
	}
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	pid := t.TempDir() + "/pid"
	c := exec.Command(os.Args[0], "-test.run=^TestAuditPortInUse$")
	c.Env = append(os.Environ(), fmt.Sprint("AUDIT_PORT=", l.Addr().(*net.TCPAddr).Port), "AUDIT_PID="+pid)
	b, _ := c.CombinedOutput()
	if strings.Contains(string(b), "panic: listen tcp") {
		t.Errorf("UI port in use: kit panics; first line: %.120s", b[strings.Index(string(b), "panic"):])
	}
}

// with the UI on: run under -race
func TestAuditUIRace(t *testing.T) {
	tmp(t)
	wf := &types.Workflow{}
	yaml.Unmarshal([]byte(`{tasks: {a: {}}}`), wf)
	for i := 0; i < 30; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		RunSubgraph(ctx, cancel, freePort(t), false, log.New(io.Discard, "", 0), wf, []string{"a"}, nil)
		cancel()
	}
}
