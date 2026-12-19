package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestAdjudicationSchedulerLogsRawInsteadOfEffectiveHostPort(t *testing.T) {
	var port types.Port
	if err := json.Unmarshal([]byte(`{"containerPort":8080}`), &port); err != nil {
		t.Fatal(err)
	}
	if port.HostPort != 0 || port.GetHostPort() != 8080 {
		t.Fatalf("raw/effective host ports = %d/%d, want 0/8080", port.HostPort, port.GetHostPort())
	}

	// The service becomes stalled before the independent job finishes.  Its
	// finished event then makes the scheduler print the all-running port list.
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldwd) })
	zero := int32(0)
	wf := &types.Workflow{
		TerminationGracePeriodSeconds: &zero,
		Tasks: types.Tasks{
			"service": {
				Command:        []string{"sh", "-c", "sleep 60"},
				Ports:          types.Ports{port},
				StalledTimeout: &metav1.Duration{Duration: time.Millisecond},
			},
			"job": {Command: []string{"sh", "-c", "sleep 0.05"}},
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := time.AfterFunc(300*time.Millisecond, cancel)
	defer stop.Stop()
	var output bytes.Buffer
	if err := RunSubgraph(ctx, cancel, 0, false, log.New(&output, "", 0), wf, []string{"service", "job"}, nil); err != nil {
		t.Fatalf("RunSubgraph returned %v; logs:\n%s", err, output.String())
	}
	if got := output.String(); !strings.Contains(got, "http://localhost:0") || strings.Contains(got, "http://localhost:8080") {
		t.Fatalf("scheduler port log = %q; want raw port 0 rather than effective port 8080", got)
	}
}
