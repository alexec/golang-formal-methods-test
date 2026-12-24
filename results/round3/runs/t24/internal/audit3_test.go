package internal

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// Like TestAudit_SemaphoreRetrigger, but other tasks watch the same file, so
// the main loop handles their poison pills while b's phase is briefly "failed".
func TestAudit_SemaphoreRetriggerBusy(t *testing.T) {
	early := 0
	for range 8 {
		t.Chdir(t.TempDir())
		os.WriteFile("src", nil, 0o644)
		tasks := types.Tasks{
			"holder": {Sh: "sleep 2", Semaphore: "s"},
			"gate":   {Sh: "sleep 0.2"},
			"b":      {Sh: "touch b", Semaphore: "s", Watch: types.Strings{"src"}, Dependencies: types.Strings{"gate"}},
		}
		names := []string{"holder", "b"}
		for i := range 20 {
			n := fmt.Sprintf("w%d", i)
			tasks[n] = types.Task{Watch: types.Strings{"src"}}
			names = append(names, n)
		}
		wf := &types.Workflow{Semaphores: map[string]int{"s": 1}, TerminationGracePeriodSeconds: ptr(int32(0)), Tasks: tasks}
		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(800 * time.Millisecond); os.WriteFile("src", []byte("x"), 0o644) }()
		st := time.Now()
		out := &slowBuf{}
		err := RunSubgraph(ctx, cancel, 0, false, log.New(out, "", log.Lmicroseconds), wf, names, nil)
		cancel()
		if strings.Contains(out.String(), "exiting because task \"b\" failed") {
			if early++; early == 1 {
				t.Logf("err=%v after %s", err, time.Since(st))
				for _, l := range strings.Split(out.String(), "\n") {
					if strings.Contains(l, "[b]") || strings.Contains(l, "exiting") {
						t.Log(l)
					}
				}
			}
		}
	}
	if early > 0 {
		t.Errorf("workflow terminated in %d/8 runs", early)
	}
}

func TestAudit_SemaphoreZero(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Semaphores: map[string]int{"s": 0}, Tasks: types.Tasks{"a": {Semaphore: "s"}}}
	if r := run(t, wf, 2*time.Second, []string{"a"}, nil, nil); r.timedOut {
		t.Error("accepted, but the task can never start")
	}
}
