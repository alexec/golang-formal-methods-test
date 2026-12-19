package internal

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// This reproduces claim 1's ordering: B finishes while A is still running,
// and both are parents of C. C must still be dispatched exactly once.
func TestAdjudicationChildWaitsForAllJobParents(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(wd); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
	t.Setenv("PWD", dir)
	started := filepath.Join(dir, "a-started")
	result := filepath.Join(dir, "c-runs")
	qStarted, qResult := strconv.Quote(started), strconv.Quote(result)

	wf := &types.Workflow{Tasks: types.Tasks{
		"A": {Command: types.Strings{"sh"}, Args: types.Strings{"-c", "echo started > " + qStarted + "; sleep 0.25"}},
		"B": {Command: types.Strings{"sh"}, Args: types.Strings{"-c", "while [ ! -f " + qStarted + " ]; do sleep 0.01; done"}},
		"C": {Command: types.Strings{"sh"}, Args: types.Strings{"-c", "echo run >> " + qResult}, Dependencies: types.Strings{"A", "B"}},
	}}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"C"}, nil)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunSubgraph returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("RunSubgraph did not finish")
	}

	b, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(strings.Fields(string(b))); got != 1 {
		t.Fatalf("C ran %d times, want 1; output %q", got, b)
	}
}
