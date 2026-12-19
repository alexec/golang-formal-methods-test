package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// These tests record the behavior observed while adjudicating CLAIMS.md.
func TestClaim3EmptyPortsServiceReleasesChildObserved(t *testing.T) {
	tmp := t.TempDir()
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	var wf types.Workflow
	if err := json.Unmarshal([]byte(`{
		"terminationGracePeriodSeconds": 0,
		"tasks": {
			"svc": {"type": "Service", "ports": [], "command": ["sleep", "5"]},
			"child": {"command": ["sh", "-c", "echo child-ran"], "dependencies": ["svc"]}
		}
	}`), &wf); err != nil {
		t.Fatal(err)
	}
	if wf.Tasks["svc"].Ports != nil {
		t.Fatalf("ports: [] decoded to non-nil %#v, want nil", wf.Tasks["svc"].Ports)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var output bytes.Buffer
	err = RunSubgraph(ctx, cancel, 0, false, log.New(&output, "", 0), &wf, []string{"child"}, nil)
	if err != nil {
		t.Fatalf("RunSubgraph returned %v; child should complete and stop the service", err)
	}
	if !strings.Contains(output.String(), "no ports to expose") {
		t.Fatalf("service did not take the no-ports path:\n%s", output.String())
	}
	childLog, err := os.ReadFile(filepath.Join("logs", "child.log"))
	if err != nil {
		t.Fatalf("child log was not created: %v", err)
	}
	if !strings.Contains(string(childLog), "child-ran") {
		t.Fatalf("child log did not show execution: %q", childLog)
	}
}

func TestClaim4NumericPortLeavesRawHostPortZeroObserved(t *testing.T) {
	var wf types.Workflow
	if err := json.Unmarshal([]byte(`{"tasks":{"web":{"type":"service","ports":8080}}}`), &wf); err != nil {
		t.Fatal(err)
	}
	port := wf.Tasks["web"].Ports[0]
	if port.HostPort != 0 || port.GetHostPort() != 8080 {
		t.Fatalf("numeric port parsed as %#v; want raw host port 0 with effective host port 8080", port)
	}
}
