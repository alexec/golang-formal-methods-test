//dir: internal

package internal

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// Tasks with the same mutex must not overlap, whatever the semaphores are called.
func TestC22MutexExcludesNextToSemaphore(t *testing.T) {
	t.Chdir(t.TempDir())
	const job = `mkdir busy || touch overlap; sleep 0.3; rmdir busy; true`
	wf := c22Workflow(t, `{"semaphores":{"db":2},"tasks":{
		"seed":{"sh":"true","semaphore":"db"},
		"m1":{"sh":"`+job+`","mutex":"db","dependencies":["seed"]},
		"m2":{"sh":"`+job+`","mutex":"db","dependencies":["seed"]}}}`)
	if err := c22Run(t, wf, 20*time.Second, nil, "m1", "m2"); err != nil {
		t.Fatal(err)
	}
	if c22Exists("overlap") {
		t.Fatal("two tasks held the mutex at the same time")
	}
}

func c22Workflow(t *testing.T, s string) *types.Workflow {
	t.Helper()
	wf := &types.Workflow{}
	if err := json.Unmarshal([]byte(s), wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

func c22Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func c22Write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

// c22Run runs the tasks until they complete, until() is true, or the time is up.
func c22Run(t *testing.T, wf *types.Workflow, limit time.Duration, until func() bool, names ...string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if until != nil && until() {
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	return RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, names, nil)
}
