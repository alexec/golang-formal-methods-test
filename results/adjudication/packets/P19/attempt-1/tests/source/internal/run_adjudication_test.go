package internal

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func TestAdjudicationNoPortServiceQueuesChildBeforeReadiness(t *testing.T) {
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	if err := os.Chdir(temp); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldDir)

	marker := filepath.Join(temp, "child-ran")
	zero := int32(0)
	wf := &types.Workflow{TerminationGracePeriodSeconds: &zero, Tasks: types.Tasks{
		"svc": {
			Type: types.TaskTypeService,
			Sh:   "sleep 30",
			ReadinessProbe: &types.Probe{
				TCPSocket:           &types.TCPSocketAction{Port: 1},
				InitialDelaySeconds: 2,
				PeriodSeconds:       1,
				FailureThreshold:    20,
			},
		},
		"child": {Sh: "touch " + marker, Dependencies: types.Strings{"svc"}},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	started := time.Now()
	if err := RunSubgraph(ctx, cancel, 0, false, log.New(&bytes.Buffer{}, "", 0), wf, []string{"child"}, nil); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed >= 2*time.Second {
		t.Fatalf("dependent completed after the readiness probe's initial delay: %s", elapsed)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("dependent did not run: %v", err)
	}
}
