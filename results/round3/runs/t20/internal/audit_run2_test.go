package internal

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestAudit2ReadinessProbeWithoutPorts(t *testing.T) {
	t.Chdir(t.TempDir())
	port := freePort(t) // nothing listens: never ready
	start(t, parse(t, fmt.Sprintf(`
tasks:
  s: {type: Service, sh: "sleep 60", readinessProbe: {tcpSocket: {port: %d}, periodSeconds: 1}}
  child: {sh: "touch child.ran", dependencies: [s]}
`, port)), "child")
	time.Sleep(time.Second)
	if exists("child.ran") {
		t.Error("child ran before the service was ready")
	}
}

func TestAudit2LateProbeOverwritesFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { time.Sleep(2 * time.Second) }))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	start(t, parse(t, fmt.Sprintf(`
tasks:
  s:
    restartPolicy: OnFailure
    sh: "sleep 1.5; exit 1"
    ports: "%d"
    readinessProbe: {httpGet: {port: %d, path: /}, initialDelaySeconds: 1, periodSeconds: 1}
  child: {sh: "touch child.ran", dependencies: [s]}
`, port, port)), "child")
	time.Sleep(3500 * time.Millisecond) // t=1.5 exit, t=3 probe answer, t=4.5 restart
	if exists("child.ran") {
		t.Error("child started while the service process was dead")
	}
}

func TestAudit2StalledWhileStartingUnblocks(t *testing.T) {
	t.Chdir(t.TempDir())
	port := freePort(t)
	wf := parse(t, fmt.Sprintf(`
tasks:
  s: {sh: "sleep 60", ports: "%d"}
  a: {sh: "sleep 2"}
  child: {sh: "touch child.ran", dependencies: [s, a]}
`, port))
	s := wf.Tasks["s"]
	s.StalledTimeout = &metav1.Duration{Duration: time.Second}
	wf.Tasks["s"] = s
	start(t, wf, "child")
	time.Sleep(3 * time.Second)
	if exists("child.ran") {
		t.Error("child ran, but the service never opened its port")
	}
}

func TestAudit2HungHTTPProbe(t *testing.T) {
	var n atomic.Int32
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) > 1 {
			<-stop // deadlocked service
		}
	}))
	defer srv.Close()
	defer close(stop)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	failed := make(chan error, 1)
	go probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: uint16(srv.Listener.Addr().(*net.TCPAddr).Port), Path: "/"}, PeriodSeconds: 1, FailureThreshold: 1}, func(ok bool, err error) {
		if !ok {
			failed <- err
		}
	})
	select {
	case <-failed:
	case <-time.After(15 * time.Second):
		t.Errorf("no failure reported in 15s; server saw %d requests", n.Load())
	}
}

func TestAudit2SkippedServiceNeverExits(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := parse(t, `tasks: {s: {type: Service, sh: "sleep 60"}}`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"s"}, []string{"s"}) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Error("only task is skipped, kit still waits")
	}
}

func TestAudit2ServiceExitRerunsChild(t *testing.T) {
	t.Chdir(t.TempDir())
	start(t, parse(t, `
tasks:
  s: {type: Service, restartPolicy: OnFailure, sh: "sleep 1"}
  c: {sh: "echo x >> c.runs", dependencies: [s]}
  hold: {sh: "sleep 60"}
`), "c", "hold")
	time.Sleep(2 * time.Second)
	if n := lines("c.runs"); n != 1 {
		t.Errorf("c ran %d times", n)
	}
}

func TestAudit2SlashInName(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, parse(t, `tasks: {build/api: {sh: "true"}}`), "build/api")
	if err, _ := r.wait(5 * time.Second); err != nil {
		t.Error(err)
	}
}

func TestAudit2HookArgsRace(t *testing.T) {
	t.Chdir(t.TempDir())
	r := start(t, parse(t, `
tasks:
  a: {sh: "sleep 0.2", lifecycle: {onSuccess: h}}
  b: {sh: "sleep 0.2", lifecycle: {onSuccess: h}}
  c: {sh: "sleep 0.2", lifecycle: {onSuccess: h}}
  h: {command: [sh, -c, "true"], args: [x]}
`), "a", "b", "c")
	r.wait(5 * time.Second)
}

func TestAudit2PortInUsePanics(t *testing.T) {
	if os.Getenv("AUDIT_PORT") != "" {
		t.Chdir(t.TempDir())
		var p int
		fmt.Sscan(os.Getenv("AUDIT_PORT"), &p)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		err := RunSubgraph(ctx, cancel, p, false, log.New(io.Discard, "", 0), parse(t, `tasks: {a: {sh: "echo $$ > $OUT; exec sleep 5"}}`), []string{"a"}, nil)
		fmt.Println("RETURNED", err)
		return
	}
	l, _ := net.Listen("tcp", "localhost:0")
	defer l.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAudit2PortInUsePanics$")
	cmd.Env = append(os.Environ(), fmt.Sprintf("AUDIT_PORT=%d", l.Addr().(*net.TCPAddr).Port), "OUT=/dev/null")
	out, _ := cmd.CombinedOutput()
	if strings.Contains(string(out), "panic:") {
		t.Errorf("%.300s", out)
	}
}
