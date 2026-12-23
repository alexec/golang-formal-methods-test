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

// A service with an empty list of ports must let its children start.
func TestC23ServiceWithEmptyPortsStartsChildren(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := c23Workflow(t, `{"tasks":{
		"worker":{"type":"Service","command":["sleep","60"],"ports":[]},
		"job":{"sh":"touch done","dependencies":["worker"]}}}`)
	_ = c23Run(t, wf, 3*time.Second, func() bool { return c23Exists("done") }, "job", "worker")
	if !c23Exists("done") {
		t.Fatal("the task after the service did not run")
	}
}

func c23Workflow(t *testing.T, s string) *types.Workflow {
	t.Helper()
	wf := &types.Workflow{}
	if err := json.Unmarshal([]byte(s), wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

func c23Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func c23Write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

// c23Run runs the tasks until they complete, until() is true, or the time is up.
func c23Run(t *testing.T, wf *types.Workflow, limit time.Duration, until func() bool, names ...string) error {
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
