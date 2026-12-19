package internal

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// TestAdjudicationServiceCompletionDispatchesChildTwice reproduces claim 1.
// The hold job keeps the graph alive after the service completes, giving its
// completion notification an opportunity to dispatch the already-run child.
func TestAdjudicationServiceCompletionDispatchesChildTwice(t *testing.T) {
	tmp := t.TempDir()
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldDir) })

	countFile := filepath.Join(tmp, "count")
	wf := &types.Workflow{Tasks: types.Tasks{
		"service": {
			Type:          types.TaskTypeService,
			RestartPolicy: "Never",
			Sh:            "sleep 1",
		},
		"child": {
			Type:         types.TaskTypeJob,
			Dependencies: types.Strings{"service"},
			Sh:           "printf x >> \"$COUNT_FILE\"",
			Env:          types.EnvVars{"COUNT_FILE": countFile},
		},
		"hold": {Type: types.TaskTypeJob, Sh: "sleep 2"},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"child", "hold"}, nil)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunSubgraph: %v", err)
		}
	case <-time.After(12 * time.Second):
		t.Fatal("RunSubgraph did not finish")
	}
	contents, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(contents), "xx"; got != want {
		t.Fatalf("child executions = %q, want %q", got, want)
	}
}

// TestAdjudicationNumericPortsOverflow records the narrowing behavior in
// claim 2 for both a positive overflow and a negative input.
func TestAdjudicationNumericPortsOverflow(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{"70000", 4464},
		{"-1", 65535},
	} {
		var ports types.Ports
		if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
			t.Fatalf("json.Unmarshal(%s): %v", tc.input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != tc.want {
			t.Fatalf("json.Unmarshal(%s) = %#v, want one port with %d", tc.input, ports, tc.want)
		}
	}
}

// TestAdjudicationURLPortOverflow records the ignored ParseUint errors in the
// HTTP action and probe parsers.
func TestAdjudicationURLPortOverflow(t *testing.T) {
	const input = "http://localhost:70000/"
	var action types.HTTPGetAction
	if err := action.Unstring(input); err != nil {
		t.Fatalf("HTTPGetAction.Unstring(%q): %v", input, err)
	}
	var probe types.Probe
	if err := probe.Unstring(input); err != nil {
		t.Fatalf("Probe.Unstring(%q): %v", input, err)
	}
	if action.Port != 65535 || probe.HTTPGet == nil || probe.HTTPGet.Port != 65535 {
		t.Fatalf("ports = HTTP %d, Probe %#v; want 65535 for both", action.Port, probe.HTTPGet)
	}
}
