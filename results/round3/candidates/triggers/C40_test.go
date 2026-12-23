//dir: internal

package internal

import (
	"context"
	"io"
	"log"
	"os"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// A service that waits for a seat must start when the seat becomes free.
func TestC40QueuedServiceStarts(t *testing.T) {
	t.Chdir(t.TempDir())
	grace := int32(0)
	wf := &types.Workflow{
		TerminationGracePeriodSeconds: &grace,
		Semaphores:                    map[string]int{"cpu": 1},
		Tasks: types.Tasks{
			"build": {Sh: "touch building; sleep 2", Semaphore: "cpu"},
			"gate":  {Sh: "until [ -e building ]; do sleep 0.05; done"},
			"api": {Sh: "touch api-started; exec sleep 60", Semaphore: "cpu", Dependencies: types.Strings{"gate"},
				LivenessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 1}, PeriodSeconds: 1, FailureThreshold: 1}},
		}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"build", "api"}, nil)
	}()
	defer func() { cancel(); <-done }()
	for i := 0; i < 400; i++ {
		if _, err := os.Stat("api-started"); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the service never started, although the seat is free")
}
