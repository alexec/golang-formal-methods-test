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

// A build that was interrupted part-way must run again.
func TestC26InterruptedBuildRunsAgain(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("out", 0755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, x := range []struct {
		path string
		age  time.Duration
	}{{"out/a", time.Minute}, {"out/b", time.Hour}, {"in.txt", 2 * time.Minute}, {"out", time.Hour}} {
		if x.path != "out" {
			c26Write(t, x.path, "x")
		}
		if err := os.Chtimes(x.path, now.Add(-x.age), now.Add(-x.age)); err != nil {
			t.Fatal(err)
		}
	}
	wf := c26Workflow(t, `{"tasks":{"build":{"sh":"touch ran","watch":["in.txt"],"targets":["out"]}}}`)
	if err := c26Run(t, wf, 20*time.Second, nil, "build"); err != nil {
		t.Fatal(err)
	}
	if !c26Exists("ran") {
		t.Fatal("the build was skipped although out/b is older than in.txt")
	}
}

func c26Workflow(t *testing.T, s string) *types.Workflow {
	t.Helper()
	wf := &types.Workflow{}
	if err := json.Unmarshal([]byte(s), wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

func c26Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func c26Write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

// c26Run runs the tasks until they complete, until() is true, or the time is up.
func c26Run(t *testing.T, wf *types.Workflow, limit time.Duration, until func() bool, names ...string) error {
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
