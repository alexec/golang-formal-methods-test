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

// The list format of tasks must keep each task and its name.
func TestC24LegacyTaskListRuns(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := c24Workflow(t, `{"spec":{"tasks":[
		{"name":"one","sh":"touch one"},
		{"name":"two","sh":"touch two","dependencies":["one"]}]}}`)
	if err := c24Run(t, wf, 20*time.Second, nil, "two"); err != nil {
		t.Fatal(err)
	}
	if !c24Exists("one") || !c24Exists("two") {
		t.Fatal("not all tasks ran")
	}
}

func c24Workflow(t *testing.T, s string) *types.Workflow {
	t.Helper()
	wf := &types.Workflow{}
	if err := json.Unmarshal([]byte(s), wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

func c24Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func c24Write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

// c24Run runs the tasks until they complete, until() is true, or the time is up.
func c24Run(t *testing.T, wf *types.Workflow, limit time.Duration, until func() bool, names ...string) error {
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
