package internal

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func TestAdjudicationParentsCanStartChildTwice(t *testing.T) {
	for attempt := 0; attempt < 200; attempt++ {
		tmp := t.TempDir()
		target := filepath.Join(tmp, "already-built")
		if err := os.WriteFile(target, nil, 0600); err != nil {
			t.Fatal(err)
		}
		wf := &types.Workflow{Tasks: types.Tasks{
			"a": {Targets: []string{target}, Log: filepath.Join(tmp, "a.log")},
			"b": {Targets: []string{target}, Log: filepath.Join(tmp, "b.log")},
			"child": {
				Dependencies: []string{"a", "b"},
				Log:          filepath.Join(tmp, "child.log"),
			},
		}}
		var output bytes.Buffer
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		done := make(chan error, 1)
		go func() {
			done <- RunSubgraph(ctx, cancel, 0, false, log.New(&output, "", 0), wf, []string{"child"}, nil)
		}()
		select {
		case err := <-done:
			cancel()
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatal("scheduler did not finish")
		}
		if got := strings.Count(output.String(), "[child] (succeeded)"); got >= 2 {
			return
		}
	}
	t.Fatal("did not observe two successful child invocations in 200 attempts")
}

func TestAdjudicationDisabledUIBackpressuresStatus(t *testing.T) {
	tasks := types.Tasks{}
	names := make([]string, 40)
	for i := range names {
		names[i] = "job" + string(rune('a'+i))
		tasks[names[i]] = types.Task{}
	}
	wf := &types.Workflow{Tasks: tasks}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, names, nil) }()
	select {
	case err := <-done:
		cancel()
		t.Fatalf("scheduler completed despite 120 undrained status sends: %v", err)
	case <-time.After(500 * time.Millisecond):
		// This is the expected blocked state. Cancellation activates the
		// runner's draining path so the goroutines can terminate.
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler remained blocked after cancellation")
	}
}

func TestAdjudicationStallInterleavingOverwritesFinalPhase(t *testing.T) {
	node := &TaskNode{Phase: "running"}
	// These are the three operations in run.go's timer callback and completion
	// path. getPhase releases its read lock before the callback calls setStatus.
	if phase := node.getPhase(); phase != "running" {
		t.Fatalf("timer saw %q, want running", phase)
	}
	node.setStatus("succeeded", "")
	node.setStatus("stalled", "no output")
	if got := node.getPhase(); got != "stalled" {
		t.Fatalf("stale callback did not overwrite final phase: %q", got)
	}
}

func TestAdjudicationPortParsersAcceptInvalidValues(t *testing.T) {
	var port types.Port
	if err := port.Unstring("not-a-port:80"); err != nil {
		t.Fatalf("Port.Unstring unexpectedly rejected malformed container component: %v", err)
	}
	if port.ContainerPort != 0 || port.HostPort != 80 {
		t.Fatalf("unexpected accepted port: %#v", port)
	}
	var ports types.Ports
	if err := json.Unmarshal([]byte("70000"), &ports); err != nil {
		t.Fatalf("Ports unexpectedly rejected 70000: %v", err)
	}
	if len(ports) != 1 || ports[0].ContainerPort != 4464 {
		t.Fatalf("unexpected numeric port result: %#v", ports)
	}
	var httpGet types.HTTPGetAction
	if err := httpGet.Unstring("http://localhost:70000"); err != nil {
		t.Fatalf("HTTPGetAction unexpectedly rejected 70000: %v", err)
	}
	if httpGet.Port != 65535 {
		t.Fatalf("unexpected HTTP port result: %#v", httpGet)
	}
}
