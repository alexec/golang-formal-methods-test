//dir: internal

package internal

import (
	"context"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// Ctrl-C after a task failed must still run the onFailure hook of the graph.
func TestC39GraphHookRunsAfterInterrupt(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{
		Lifecycle: &types.Lifecycle{OnFailure: "report"},
		Tasks: types.Tasks{
			"a":        {Sh: "exit 1", RestartPolicy: "OnFailure", Lifecycle: &types.Lifecycle{OnFailure: "a-failed"}},
			"a-failed": {Sh: "touch a-failed"},
			"report":   {Sh: "touch reported"},
		}}
	// as the command line does
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"a"}, nil)
	}()
	for i := 0; ; i++ {
		if _, err := os.Stat("a-failed"); err == nil {
			break
		}
		if i > 300 {
			t.Fatal("the task did not fail")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("want an error for the failed task")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("kit does not exit")
	}
	if _, err := os.Stat("reported"); err != nil {
		t.Fatalf("the onFailure hook of the graph did not run: %v", err)
	}
}
