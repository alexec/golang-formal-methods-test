package internal

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// This uses a bounded context so a blocked child cannot make the test hang.
func TestAdjudicationNonNilEmptyPortsBlockDependent(t *testing.T) {
	run := func(ports types.Ports) bool {
		t.Helper()
		dir := t.TempDir()
		oldDir, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chdir(oldDir) }()

		zero := int32(0)
		marker := filepath.Join(dir, "child-ran")
		wf := &types.Workflow{Tasks: types.Tasks{
			"service": {Type: types.TaskTypeService, Ports: ports, Sh: "sleep 30"},
			"child":   {Dependencies: types.Strings{"service"}, Sh: "touch " + marker},
		}, TerminationGracePeriodSeconds: &zero}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(750*time.Millisecond, cancel)
		done := make(chan error, 1)
		go func() {
			done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"child"}, nil)
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("RunSubgraph returned error: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("RunSubgraph did not return by its deadline")
		}
		_, err = os.Stat(marker)
		return err == nil
	}

	if run(types.Ports{}) {
		t.Fatal("dependent ran with a non-nil empty Ports slice")
	}
	if !run(nil) {
		t.Fatal("control: dependent did not run when Ports was nil")
	}
}
