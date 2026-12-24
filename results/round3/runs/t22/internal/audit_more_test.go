package internal

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAuditReadinessIgnoredWithoutPorts(t *testing.T) {
	t.Chdir(t.TempDir())
	port := probeServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }) // never ready
	auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "sleep 60", readinessProbe: "http://localhost:%d/?period=1s"}
  c: {sh: "echo c>>o", dependencies: s}
`, port), 2*time.Second, []string{"c"}, nil)
	if lines("o") != 0 {
		t.Error("child ran although the readiness probe never succeeded")
	}
}

func TestAuditDeadProcessMarkedRunning(t *testing.T) {
	t.Chdir(t.TempDir())
	port := probeServer(t, func(w http.ResponseWriter, r *http.Request) {}) // someone else owns the port
	auditRun(t, fmt.Sprintf(`
tasks:
  s: {sh: "echo address in use; exit 1", ports: %d, readinessProbe: "http://localhost:%d/?period=1s&initialDelay=1s"}
  c: {sh: "echo c>>o", dependencies: s}
`, port, port), 2500*time.Millisecond, []string{"c"}, nil)
	if lines("o") != 0 {
		t.Error("service process had exited 1, but it was marked running and the child ran")
	}
}

func TestAuditLogCreateFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	_, self, out := auditRun(t, `
tasks:
  s: {type: Service, sh: "sleep 60", log: nodir/s.log}
  c: {sh: "echo c>>o", dependencies: s}
`, 5*time.Second, []string{"s", "c"}, nil)
	if !self && !strings.Contains(out, "restarting") {
		t.Errorf("service failed on log creation, neither restarted nor exited; child ran %d time(s)", lines("o"))
	}
}

func TestAuditGraphHookOnInterrupt(t *testing.T) {
	t.Chdir(t.TempDir())
	go func() { time.Sleep(time.Second); syscall.Kill(os.Getpid(), syscall.SIGINT) }()
	_, _, out := auditRun(t, `
lifecycle: {onFailure: h}
tasks:
  a: {sh: "exit 1", restartPolicy: OnFailure}
  s: {type: Service, sh: "sleep 60"}
  h: {sh: "echo h>>o"}
`, 1200*time.Millisecond, []string{"a", "s"}, nil)
	if lines("o") == 0 {
		t.Errorf("graph has a failed task, but onFailure did not run (%v)", strings.Contains(out, "lifecycle hook failed"))
	}
}
