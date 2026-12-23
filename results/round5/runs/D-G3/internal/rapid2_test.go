package internal

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"pgregory.net/rapid"
)

func srvPort(s *httptest.Server) uint16 { return uint16(s.Listener.Addr().(*net.TCPAddr).Port) }

// A silent run that starts later than the timeout must be marked too.
func TestRapid2StalledNever(t *testing.T) {
	tmp(t)
	rapid.Check(t, func(t *rapid.T) {
		dep := rapid.SampledFrom([]int{0, 700}).Draw(t, "depMs")
		r := start(&types.Workflow{Tasks: types.Tasks{
			"dep": {Sh: fmt.Sprintf("sleep %.2f", float64(dep)/1000)},
			"a":   {Sh: "sleep 1.2", Dependencies: types.Strings{"dep"}, StalledTimeout: &metav1.Duration{Duration: 500 * time.Millisecond}},
		}}, []string{"a"}, nil)
		r.wait(6 * time.Second)
		if !strings.Contains(r.log.String(), "no output for") {
			t.Fatalf("dep=%dms: a was silent for 1.2s (timeout 500ms) and was not marked stalled", dep)
		}
	})
}

// A dependent of a service with a readiness probe starts after the probe succeeds.
func TestRapid2ReadyBeforeProbe(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		f := filepath.Join(root, fmt.Sprint("q", iter.Add(1)))
		var ok atomic.Bool
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if !ok.Load() {
				w.WriteHeader(500)
			}
		}))
		defer s.Close()
		a := types.Task{Type: types.TaskTypeService, Sh: "exec sleep 60", ReadinessProbe: &types.Probe{HTTPGet: &types.HTTPGetAction{Port: srvPort(s)}, InitialDelaySeconds: 1, PeriodSeconds: 1}}
		ports := rapid.Bool().Draw(t, "hasPorts")
		if ports {
			a.Ports = types.Ports{{ContainerPort: srvPort(s)}}
		}
		r := start(&types.Workflow{Tasks: types.Tasks{"a": a, "b": {Sh: "echo x > " + f, Dependencies: types.Strings{"a"}}}}, []string{"b"}, nil)
		early := until(1300*time.Millisecond, func() bool { return read(f) != "" })
		r.wait(0)
		if early {
			t.Fatalf("hasPorts=%v: b started although a's readiness probe never succeeded\n%s", ports, r.log)
		}
	})
}

// Directory watch: a source change is not lost when the target is written soon after.
func TestRapid2WatchTarget(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		dir := filepath.Join(root, fmt.Sprint("w", iter.Add(1)))
		_ = os.MkdirAll(filepath.Join(dir, "src"), 0o755)
		src, seenf := filepath.Join(dir, "src", "f"), filepath.Join(dir, "seen")
		_ = os.WriteFile(src, []byte("0"), 0o644)
		port := os.Getenv("NOPORT") == "" && rapid.Bool().Draw(t, "hasPort")
		k := types.Task{WorkingDir: dir, Watch: types.Strings{"src"}, Targets: types.Strings{"src/out"}, Type: types.TaskTypeService, Sh: "cat src/f > seen; exec sleep 60"}
		if port {
			k.Ports = types.Ports{{ContainerPort: 1}}
		}
		r := start(&types.Workflow{Tasks: types.Tasks{"a": k}}, []string{"a"}, nil)
		defer r.wait(0)
		if !until(3*time.Second, func() bool { return read(seenf) == "0" }) {
			t.Fatal("no first run")
		}
		gap := rapid.SampledFrom([]int{-1, 20, 60, 200}).Draw(t, "targetWriteAfterMs")
		_ = os.WriteFile(src, []byte("1"), 0o644)
		if gap >= 0 {
			time.Sleep(time.Duration(gap) * time.Millisecond)
			_ = os.WriteFile(filepath.Join(dir, "src", "out"), []byte("x"), 0o644)
		}
		if !until(1500*time.Millisecond, func() bool { return read(seenf) == "1" }) {
			t.Fatalf("hasPort=%v gap=%d: source change lost\n%s", port, gap, r.log)
		}
	})
}

// File watch: atomic saves (write temp file, rename) start the task again.
func TestRapid2WatchRename(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		dir := filepath.Join(root, fmt.Sprint("n", iter.Add(1)))
		_ = os.MkdirAll(dir, 0o755)
		src, seenf := filepath.Join(dir, "f"), filepath.Join(dir, "seen")
		_ = os.WriteFile(src, []byte("0"), 0o644)
		r := start(&types.Workflow{Tasks: types.Tasks{"a": {WorkingDir: dir, Watch: types.Strings{"f"}, Type: types.TaskTypeService, Sh: "cat f > seen; exec sleep 60"}}}, []string{"a"}, nil)
		defer r.wait(0)
		until(3*time.Second, func() bool { return read(seenf) == "0" })
		for i, op := range rapid.SliceOfN(rapid.SampledFrom([]string{"write", "rename"}), 1, 2).Draw(t, "ops") {
			v := []byte(fmt.Sprint(i + 1))
			if op == "write" {
				_ = os.WriteFile(src, v, 0o644)
			} else {
				_ = os.WriteFile(src+"~", v, 0o644)
				_ = os.Rename(src+"~", src)
			}
			if !until(1200*time.Millisecond, func() bool { return read(seenf) == string(v) }) {
				t.Fatalf("%s number %d: no run for the new content", op, i+1)
			}
		}
	})
}

// A probe with no answer is a failure.
func TestRapid2ProbeHang(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		hang := rapid.Bool().Draw(t, "serverHangs")
		rel := make(chan struct{})
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if hang {
				<-rel
			}
			w.WriteHeader(500)
		}))
		defer s.Close()
		defer close(rel)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var bad atomic.Int64
		go probeLoop(ctx, types.Probe{HTTPGet: &types.HTTPGetAction{Port: srvPort(s)}, PeriodSeconds: -1, FailureThreshold: 1}, func(bool, error) { bad.Add(1) })
		if !until(5*time.Second, func() bool { return bad.Load() > 0 }) {
			t.Fatalf("hangs=%v: no failure reported after 5s with failureThreshold 1", hang)
		}
	})
}

// A probe reply that arrives after its run was replaced does not change the new run.
func TestRapid2StaleProbe(t *testing.T) {
	root := tmp(t)
	var iter atomic.Int64
	rapid.Check(t, func(t *rapid.T) {
		dir := filepath.Join(root, fmt.Sprint("s", iter.Add(1)))
		_ = os.MkdirAll(dir, 0o755)
		src := filepath.Join(dir, "f")
		_ = os.WriteFile(src, nil, 0o644)
		delay := rapid.SampledFrom([]int{0, 600}).Draw(t, "firstReplyMs")
		var n atomic.Int64
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if n.Add(1) == 1 && delay > 0 {
				time.Sleep(time.Duration(delay) * time.Millisecond)
				w.WriteHeader(500)
			}
		}))
		defer s.Close()
		r := start(&types.Workflow{Tasks: types.Tasks{"a": {WorkingDir: dir, Watch: types.Strings{"f"}, Type: types.TaskTypeService, Sh: "echo s >> runs; exec sleep 60",
			LivenessProbe: &types.Probe{HTTPGet: &types.HTTPGetAction{Port: srvPort(s)}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1}}}}, []string{"a"}, nil)
		until(3*time.Second, func() bool { return n.Load() == 1 })
		_ = os.WriteFile(src, []byte("x"), 0o644) // run 2 replaces run 1
		time.Sleep(800 * time.Millisecond)
		runs := strings.Count(read(filepath.Join(dir, "runs")), "s")
		l := r.log.String()
		r.wait(0)
		if runs == 2 && strings.Contains(l, "liveness probe failed") {
			t.Fatalf("run 2 is up but the reply to run 1's probe set the phase to failed\n%s", l)
		}
	})
}

// A probe definition that is accepted does not panic.
func TestRapid2ProbePanic(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		js := rapid.SampledFrom([]string{`"tcp://localhost:1"`, `{"periodSeconds":1}`, `{}`}).Draw(t, "probe")
		var p types.Probe
		if p.UnmarshalJSON([]byte(js)) != nil {
			return
		}
		k := types.Task{ReadinessProbe: &p}
		if k.Validate() != nil {
			return
		}
		p.PeriodSeconds = -1
		ctx, cancel := context.WithCancel(context.Background())
		var msg any
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer func() { msg = recover() }()
			probeLoop(ctx, p, func(bool, error) {})
		}()
		time.Sleep(50 * time.Millisecond)
		cancel()
		<-done
		if msg != nil {
			t.Fatalf("probe %s: panic: %v", js, msg)
		}
	})
}

// Confirmation in a real process: kit exits; is the child still there?
func TestConfirmOrphan(t *testing.T) {
	if d := os.Getenv("ORPHAN_DIR"); d != "" {
		_ = os.Chdir(d)
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			until(3*time.Second, func() bool { return len(read("pid")) > 1 })
			time.Sleep(50 * time.Millisecond)
			cancel()
		}()
		wf := &types.Workflow{TerminationGracePeriodSeconds: grace(1), Tasks: types.Tasks{"a": {
			Sh: `sh -c 'trap "" TERM; echo $$ > pid; for i in 1 2 3 4 5 6; do sleep 1; done' >/dev/null 2>&1 & wait`}}}
		_ = RunSubgraph(ctx, cancel, 0, false, log.Default(), wf, []string{"a"}, nil)
		os.Exit(0)
	}
	d := t.TempDir()
	c := exec.Command(os.Args[0], "-test.run=^TestConfirmOrphan$")
	c.Env = append(os.Environ(), "ORPHAN_DIR="+d)
	out, err := c.CombinedOutput()
	pid, _ := strconv.Atoi(strings.TrimSpace(read(filepath.Join(d, "pid"))))
	time.Sleep(2 * time.Second)
	if pid > 0 && syscall.Kill(pid, 0) == nil {
		t.Fatalf("kit exited (%v) and 2s later (grace 1s) child %d is still alive\n%s", err, pid, out)
	}
}
