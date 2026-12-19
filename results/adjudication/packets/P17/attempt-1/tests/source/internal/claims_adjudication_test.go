package internal

import (
	"bytes"
	"context"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func withAdjudicationDir(t *testing.T) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func TestAdjudicationReadinessFailureEndsCancelled(t *testing.T) {
	withAdjudicationDir(t)
	zero := int32(0)
	wf := &types.Workflow{TerminationGracePeriodSeconds: &zero, Tasks: types.Tasks{
		"svc": {
			Type:    types.TaskTypeService,
			Ports:   types.Ports{{ContainerPort: 12345}},
			Command: types.Strings{"sh", "-c", "sleep 30"},
			ReadinessProbe: &types.Probe{
				TCPSocket:           &types.TCPSocketAction{Port: 1},
				InitialDelaySeconds: 1,
				PeriodSeconds:       1,
				FailureThreshold:    1,
			},
		},
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var output bytes.Buffer
	if err := RunSubgraph(ctx, cancel, 0, false, log.New(&output, "", 0), wf, []string{"svc"}, nil); err != nil {
		t.Fatalf("RunSubgraph returned %v, want nil because the failed state was overwritten", err)
	}
	got := output.String()
	if !strings.Contains(got, "readiness probe failed") {
		t.Fatalf("output lacks readiness failure:\n%s", got)
	}
	if !strings.Contains(got, "[svc] (cancelled)") {
		t.Fatalf("output lacks final cancelled state:\n%s", got)
	}
}

func TestAdjudicationOmittedHostPortHasZeroRawValue(t *testing.T) {
	port := types.Port{ContainerPort: 8080}
	if port.HostPort != 0 {
		t.Fatalf("raw HostPort = %d, want omitted value 0", port.HostPort)
	}
	if port.GetHostPort() != 8080 {
		t.Fatalf("effective host port = %d, want 8080", port.GetHostPort())
	}
}
