package proc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/utils/strings/slices"
	"pgregory.net/rapid"
)

func alive(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	s := string(b)
	return !strings.HasPrefix(s[strings.LastIndex(s, ")")+2:], "Z")
}

type syncBuf struct {
	ch  chan struct{}
	buf bytes.Buffer
}

func newSyncBuf() *syncBuf { return &syncBuf{ch: make(chan struct{}, 1)} }
func (s *syncBuf) Write(p []byte) (int, error) {
	s.ch <- struct{}{}
	defer func() { <-s.ch }()
	return s.buf.Write(p)
}
func (s *syncBuf) String() string {
	s.ch <- struct{}{}
	defer func() { <-s.ch }()
	return s.buf.String()
}

func runHost(ctx context.Context, sh string, grace int32) (string, error, time.Duration) {
	out := newSyncBuf()
	p := New("t", types.Task{Sh: sh}, log.New(io.Discard, "", 0), types.Spec{TerminationGracePeriodSeconds: &grace})
	t0 := time.Now()
	err := p.Run(ctx, out, out)
	return out.String(), err, time.Since(t0)
}

// Oracle: a process that handles SIGTERM in less than the grace period ends
// by itself: its handler completes.
func TestRapidGracefulStop(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ms := rapid.SampledFrom([]int{0, 50, 200, 500}).Draw(t, "handlerMs")
		dir, _ := os.MkdirTemp("", "h")
		defer os.RemoveAll(dir)
		f := filepath.Join(dir, "clean")
		r := filepath.Join(dir, "ready")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			for {
				if _, err := os.Stat(r); err == nil {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			cancel()
		}()
		_, err, d := runHost(ctx, fmt.Sprintf("trap 'sleep %.3f; touch %s; exit 0' TERM; touch %s; while :; do sleep 0.02; done", float64(ms)/1000, f, r), 2)
		time.Sleep(time.Duration(ms+200) * time.Millisecond)
		if _, e := os.Stat(f); e != nil {
			t.Fatalf("grace 2s, handler %dms: handler did not complete; Run=%v after %s", ms, err, d)
		}
	})
}

// Oracle: when Run returns after cancel, no process of the task is left.
func TestRapidNoProcessLeft(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ignore := rapid.Bool().Draw(t, "childIgnoresTERM")
		detachedOut := rapid.Bool().Draw(t, "childClosesStdout")
		redir, trap := "", ""
		if detachedOut {
			redir = ">/dev/null 2>&1"
		}
		if ignore {
			trap = "trap \"\" TERM;"
		}
		dir, _ := os.MkdirTemp("", "h")
		defer os.RemoveAll(dir)
		pidf := filepath.Join(dir, "pid")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			for {
				if b, err := os.ReadFile(pidf); err == nil && len(b) > 1 {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			time.Sleep(50 * time.Millisecond)
			cancel()
		}()
		_, _, d := runHost(ctx, fmt.Sprintf("sh -c '%s echo $$ > %s; for i in 1 2 3 4 5 6 7 8 9 10; do sleep 1; done' %s & wait", trap, pidf, redir), 1)
		b, _ := os.ReadFile(pidf)
		pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		time.Sleep(20 * time.Millisecond)
		if alive(pid) {
			t.Fatalf("Run returned after %s with child %d alive", d, pid)
		}
	})
}

// Oracle: Run's result is the exit code of the command.
func TestRapidExitCode(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		code := rapid.IntRange(0, 2).Draw(t, "code")
		bg := rapid.Bool().Draw(t, "background")
		sh := fmt.Sprintf("exit %d", code)
		if bg {
			sh = "sleep 3 & " + sh
		}
		_, err, d := runHost(context.Background(), sh, 1)
		if (err == nil) != (code == 0) {
			t.Fatalf("%q: err=%v after %s", sh, err, d)
		}
	})
}

// Oracle: every configured port and mount is given to docker.
func TestRapidContainerPorts(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ps := rapid.SliceOfNDistinct(rapid.Custom(func(t *rapid.T) types.Port {
			return types.Port{ContainerPort: rapid.Uint16Range(1, 3).Draw(t, "c"), HostPort: rapid.Uint16Range(0, 5).Draw(t, "h")}
		}), 0, 4, func(p types.Port) uint16 { return p.GetHostPort() }).Draw(t, "ports")
		c := &container{Task: types.Task{Ports: ps}}
		_, b, err := c.createPorts()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range b {
			n += len(x)
		}
		if n != len(ps) {
			t.Fatalf("%v: %d bindings %v", ps, n, b)
		}
	})
}

func TestRapidContainerBinds(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		names := rapid.SampledFrom([]string{"v", "w"})
		m := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) types.VolumeMount {
			return types.VolumeMount{Name: names.Draw(t, "n"), MountPath: "/m"}
		}), 0, 3).Draw(t, "mounts")
		c := &container{Task: types.Task{VolumeMounts: m}, spec: types.Spec{Volumes: []types.Volume{{Name: "v"}}}}
		b, err := c.createBinds()
		if err == nil && len(b) != len(m) {
			t.Fatalf("mounts %v: binds %v and no error", m, b)
		}
	})
}

// Oracle: known prerequisites come first, and equal kinds keep file order.
func TestRapidSortManifests(t *testing.T) {
	before := []string{"Namespace", "Secret", "ConfigMap", "ServiceAccount", "CustomResourceDefinition", "Role", "Deployment"}
	rapid.Check(t, func(t *rapid.T) {
		ks := rapid.SliceOfN(rapid.SampledFrom(append(before, "Service", "MyCustom")), 0, 30).Draw(t, "kinds")
		var u []*unstructured.Unstructured
		for i, k := range ks {
			u = append(u, &unstructured.Unstructured{Object: map[string]any{"kind": k, "i": i}})
		}
		sortUnstructureds(u)
		for i := 1; i < len(u); i++ {
			a, b := u[i-1], u[i]
			if x, y := slices.Index(before, a.GetKind()), slices.Index(before, b.GetKind()); x >= 0 && y >= 0 && x > y {
				t.Fatalf("%s before %s", a.GetKind(), b.GetKind())
			}
			if a.GetKind() == b.GetKind() && a.Object["i"].(int) > b.Object["i"].(int) {
				t.Fatalf("two %s documents swapped (%d documents)", a.GetKind(), len(u))
			}
		}
	})
}
