package internal

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/kitproj/kit/internal/types"
)

func TestAdjudicationTaskSuccessHookCanBeCancelledByNormalCompletion(t *testing.T) {
	oldProcs := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(oldProcs)

	dir := t.TempDir()
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldWD)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	marker := filepath.Join(dir, "hook-ran")
	wf := &types.Workflow{Tasks: types.Tasks{
		"main": {
			Command:       types.Strings{"sh", "-c"},
			Args:          types.Strings{"exit 0"},
			RestartPolicy: "Never",
			Lifecycle:     &types.Lifecycle{OnSuccess: "hook"},
		},
		"hook": {
			Command: types.Strings{"sh", "-c"},
			Args:    types.Strings{"echo ran > " + marker},
		},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"main"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("hook marker exists (or stat failed: %v); wanted cancelled hook not to execute", err)
	}
}
