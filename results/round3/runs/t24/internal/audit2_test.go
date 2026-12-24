package internal

import (
	"context"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

type slowBuf struct{ safeBuf }

func (s *slowBuf) Write(p []byte) (int, error) { time.Sleep(time.Millisecond); return s.safeBuf.Write(p) }

// Two parents finishing together, with a log sink that takes 1ms per line.
func TestAudit_DiamondDoubleRunSlowLog(t *testing.T) {
	bad := 0
	for range 40 {
		t.Chdir(t.TempDir())
		wf := &types.Workflow{TerminationGracePeriodSeconds: ptr(int32(0)), Tasks: types.Tasks{
			"p0": {}, "p1": {},
			"c": {Sh: "echo x >> runs; sleep 0.2", Dependencies: types.Strings{"p0", "p1"}},
		}}
		ctx, cancel := context.WithCancel(context.Background())
		out := &slowBuf{}
		RunSubgraph(ctx, cancel, 0, false, log.New(out, "", log.Lmicroseconds), wf, []string{"c"}, nil)
		cancel()
		if strings.Count(out.String(), "job running")-2 > 1 {
			if bad++; bad == 1 {
				t.Logf("process starts=%d\n%s", lines("runs"), out.String())
			}
		}
	}
	if bad > 0 {
		t.Errorf("child was run twice in %d/40 runs", bad)
	}
}

// Waiting for the semaphore, no other dependency: re-trigger b by its watched file.
func TestAudit_SemaphoreRetrigger(t *testing.T) {
	early := 0
	for range 6 {
		t.Chdir(t.TempDir())
		os.WriteFile("src", nil, 0o644)
		wf := &types.Workflow{Semaphores: map[string]int{"s": 1}, Tasks: types.Tasks{
			"holder": {Sh: "sleep 2", Semaphore: "s"},
			"gate":   {Sh: "sleep 0.2"},
			"b":      {Sh: "touch b", Semaphore: "s", Watch: types.Strings{"src"}, Dependencies: types.Strings{"gate"}},
		}}
		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(600 * time.Millisecond); os.WriteFile("src", []byte("x"), 0o644) }()
		st := time.Now()
		out := &slowBuf{}
		err := RunSubgraph(ctx, cancel, 0, false, log.New(out, "", log.Lmicroseconds), wf, []string{"holder", "b"}, nil)
		cancel()
		if time.Since(st) < 1900*time.Millisecond {
			if early++; early == 1 {
				t.Logf("err=%v\n%s", err, out.String())
			}
		}
	}
	if early > 0 {
		t.Errorf("workflow terminated early in %d/6 runs", early)
	}
}
