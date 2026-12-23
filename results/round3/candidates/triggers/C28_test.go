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

// A task may use an envfile that an earlier task writes.
func TestC28EnvfileFromDependency(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := c28Workflow(t, `{"tasks":{
		"config":{"sh":"echo TOKEN=abc > gen.env"},
		"app":{"sh":"echo $TOKEN > got","envfile":["gen.env"],"dependencies":["config"]}}}`)
	if err := c28Run(t, wf, 20*time.Second, nil, "app"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile("got"); string(got) != "abc\n" {
		t.Fatalf("app got TOKEN %q", got)
	}
}

func c28Workflow(t *testing.T, s string) *types.Workflow {
	t.Helper()
	wf := &types.Workflow{}
	if err := json.Unmarshal([]byte(s), wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

func c28Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func c28Write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

// c28Run runs the tasks until they complete, until() is true, or the time is up.
func c28Run(t *testing.T, wf *types.Workflow, limit time.Duration, until func() bool, names ...string) error {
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
