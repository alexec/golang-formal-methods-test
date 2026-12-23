//dir: internal

package internal

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// A hook task may name the same mutex as the task that triggers it.
func TestC33HookWithSameMutexRuns(t *testing.T) {
	t.Chdir(t.TempDir())
	key := fmt.Sprintf("c33-%d", time.Now().UnixNano())
	wf := &types.Workflow{Tasks: types.Tasks{
		"migrate": {Sh: "true", Mutex: key, Lifecycle: &types.Lifecycle{OnSuccess: "seed"}},
		"seed":    {Sh: "touch seeded", Mutex: key},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"migrate"}, nil)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("kit hangs after the task succeeded")
	}
	if _, err := os.Stat("seeded"); err != nil {
		t.Fatal(err)
	}
}
