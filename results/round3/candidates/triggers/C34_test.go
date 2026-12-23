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

// A hook that prints progress must run to its end.
func TestC34HookThatPrintsRunsToTheEnd(t *testing.T) {
	t.Chdir(t.TempDir())
	wf := &types.Workflow{Tasks: types.Tasks{
		"build":  {Sh: "echo built", Lifecycle: &types.Lifecycle{OnSuccess: "notify"}},
		"notify": {Sh: "sleep 0.3; echo one; sleep 0.3; echo two; sleep 0.1; echo three; touch notified"},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"build"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("notified"); err != nil {
		t.Fatalf("the hook did not finish: %v", err)
	}
}
