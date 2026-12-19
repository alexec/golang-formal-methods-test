package internal

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func adjudicationRun(t *testing.T, wf *types.Workflow, names, skipped []string) (context.CancelFunc, <-chan error, *bytes.Buffer) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	ctx, cancel := context.WithCancel(context.Background())
	var output bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- RunSubgraph(ctx, cancel, 0, false, log.New(&output, "", 0), wf, names, skipped) }()
	return cancel, done, &output
}

func TestAdjudicationSkippedAlwaysDoesNotFinish(t *testing.T) {
	wf := &types.Workflow{Tasks: types.Tasks{
		"A": {RestartPolicy: "Always"},
	}}
	cancel, done, _ := adjudicationRun(t, wf, []string{"A"}, []string{"A"})
	select {
	case err := <-done:
		t.Fatalf("skipped Always task returned early: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("RunSubgraph did not stop after caller cancellation")
	}
}

func TestAdjudicationNoPortServiceQueuesChildBeforeReadiness(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-ran")
	zero := int32(0)
	wf := &types.Workflow{TerminationGracePeriodSeconds: &zero, Tasks: types.Tasks{
		"A": {
			Type: types.TaskTypeService, Command: types.Strings{"sh", "-c", "sleep 10"},
			ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 1}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1},
		},
		"B": {Dependencies: types.Strings{"A"}, Command: types.Strings{"sh", "-c", "echo ran > " + marker}},
	}}
	cancel, done, _ := adjudicationRun(t, wf, []string{"B"}, nil)
	defer cancel()
	deadline := time.After(700 * time.Millisecond)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case <-deadline:
			t.Fatal("dependent did not run before the first failing readiness probe")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown timed out")
	}
}

func TestAdjudicationProbeFailureBecomesCancelled(t *testing.T) {
	zero := int32(0)
	wf := &types.Workflow{TerminationGracePeriodSeconds: &zero, Tasks: types.Tasks{
		"A": {
			Type: types.TaskTypeService, Command: types.Strings{"sh", "-c", "sleep 10"},
			ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 1}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1},
		},
	}}
	cancel, done, output := adjudicationRun(t, wf, []string{"A"}, nil)
	time.Sleep(1300 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown timed out")
	}
	got := output.String()
	if !strings.Contains(got, "readiness probe failed") || !strings.Contains(got, "[A] (cancelled)") {
		t.Fatalf("output does not show failed probe overwritten by cancelled phase:\n%s", got)
	}
}

func TestAdjudicationEmptyPortsLeavesServiceStarting(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-ran")
	zero := int32(0)
	wf := &types.Workflow{TerminationGracePeriodSeconds: &zero, Tasks: types.Tasks{
		"A": {Type: types.TaskTypeService, Ports: types.Ports{}, Command: types.Strings{"sh", "-c", "sleep 10"}},
		"B": {Dependencies: types.Strings{"A"}, Command: types.Strings{"sh", "-c", "echo ran > " + marker}},
	}}
	cancel, done, _ := adjudicationRun(t, wf, []string{"B"}, nil)
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		cancel()
		t.Fatalf("dependent ran despite parent having no readiness transition: %v", err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown timed out")
	}
}

func TestAdjudicationDefaultHostPortIsReportedAsZero(t *testing.T) {
	port := types.Port{ContainerPort: 8080} // HostPort is its documented default, zero.
	if port.HostPort != 0 {
		t.Fatalf("raw HostPort = %d, want zero", port.HostPort)
	}
	if got := port.GetHostPort(); got != 8080 {
		t.Fatalf("GetHostPort() = %d, want default 8080", got)
	}
}

func TestAdjudicationDuplicateDependenciesRunChildTwice(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-runs")
	zero := int32(0)
	wf := &types.Workflow{TerminationGracePeriodSeconds: &zero, Tasks: types.Tasks{
		"A": {Command: types.Strings{"sh", "-c", "true"}},
		"B": {Dependencies: types.Strings{"A", "A"}, Command: types.Strings{"sh", "-c", "echo ran >> " + marker}},
		// C keeps the overall scheduler alive after the first B completion, so
		// both already-queued B executions get their turn under B's mutex.
		"C": {Type: types.TaskTypeService, Command: types.Strings{"sh", "-c", "sleep 10"}},
	}}
	cancel, done, _ := adjudicationRun(t, wf, []string{"B", "C"}, nil)
	defer cancel()
	deadline := time.After(time.Second)
	for {
		data, err := os.ReadFile(marker)
		if err == nil && len(strings.Fields(string(data))) == 2 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("duplicate dependencies did not run child twice; marker=%q err=%v", data, err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown timed out")
	}
}
