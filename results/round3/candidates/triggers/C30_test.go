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

// A new source file must start a build, also if a target is written just after it.
func TestC30SourceChangeNextToTargetWrite(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("src", 0755); err != nil {
		t.Fatal(err)
	}
	c30Write(t, "src/a.out", "x")
	c30Write(t, "src/b.out", "x")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes("src/a.out", old, old); err != nil {
		t.Fatal(err)
	}
	wf := c30Workflow(t, `{"tasks":{
		"build":{"sh":"echo x >> runs","watch":["src"],"targets":["src/a.out","src/b.out"]},
		"app":{"type":"Service","command":["sleep","60"]}}}`)
	runs := func() int64 {
		if info, err := os.Stat("runs"); err == nil {
			return info.Size() / 2
		}
		return 0
	}
	go func() {
		for i := 0; i < 500 && runs() == 0; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		_ = os.WriteFile("src/new.txt", []byte("x"), 0644)
		_ = os.WriteFile("src/b.out", []byte("y"), 0644)
	}()
	_ = c30Run(t, wf, 3*time.Second, func() bool { return runs() >= 2 }, "build", "app")
	if n := runs(); n != 2 {
		t.Fatalf("the build ran %d times", n)
	}
}

func c30Workflow(t *testing.T, s string) *types.Workflow {
	t.Helper()
	wf := &types.Workflow{}
	if err := json.Unmarshal([]byte(s), wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

func c30Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func c30Write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}

// c30Run runs the tasks until they complete, until() is true, or the time is up.
func c30Run(t *testing.T, wf *types.Workflow, limit time.Duration, until func() bool, names ...string) error {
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
