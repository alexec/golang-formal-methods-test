package internal

import (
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

func adjudicationChdir(t *testing.T) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Error(err)
		}
	})
}

func TestAdjudicationDependencyFanInRunsChildTwice(t *testing.T) {
	adjudicationChdir(t)
	for attempt := 0; attempt != 5; attempt++ {
		dir := t.TempDir()
		count := filepath.Join(dir, "child-runs")
		tasks := make(types.Tasks)
		parents := make(types.Strings, 10)
		for i := range parents {
			parents[i] = "parent" + string(rune('a'+i))
			// The mutex status transitions enqueue additional poison events before
			// each service independently queues c after publishing running.
			tasks[parents[i]] = types.Task{Type: types.TaskTypeService, Mutex: parents[i]}
		}
		tasks["c"] = types.Task{Dependencies: parents, Sh: "echo run >> " + count}
		wf := &types.Workflow{Tasks: tasks}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		done := make(chan error, 1)
		go func() {
			done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, append(append([]string{}, parents...), "c"), nil)
		}()
		time.Sleep(300 * time.Millisecond)
		cancel()
		if err := <-done; err != nil {
			t.Fatalf("RunSubgraph: %v", err)
		}
		b, err := os.ReadFile(count)
		if err == nil && strings.Count(string(b), "run\n") >= 2 {
			return
		}
	}
	t.Fatal("fan-in did not dispatch c twice in five schedules")
}

func TestAdjudicationStallCallbackCanOverwriteSuccess(t *testing.T) {
	node := &TaskNode{Phase: "running"}
	// These are the same separate getPhase and setStatus operations used by
	// the timer callback in RunSubgraph.  A finishing task can run between them.
	phase := node.getPhase()
	node.setStatus("succeeded", "")
	if phase == "starting" || phase == "running" {
		node.setStatus("stalled", "no output")
	}
	if got := node.getPhase(); got != "stalled" {
		t.Fatalf("phase after timer/final-status interleaving = %q; want stalled", got)
	}
}

func TestAdjudicationDisabledUIBlocksStatusDelivery(t *testing.T) {
	adjudicationChdir(t)
	tasks := make(types.Tasks)
	names := make([]string, 34)
	for i := range names {
		names[i] = "job" + string(rune('a'+i))
		tasks[names[i]] = types.Task{Mutex: "shared"}
	}
	wf := &types.Workflow{Tasks: tasks}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, names, nil)
	}()

	select {
	case err := <-done:
		t.Fatalf("workflow completed before status channel filled: %v", err)
	case <-time.After(300 * time.Millisecond):
		// With no UI server, no goroutine drains the 100-slot status channel.
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("workflow after cancellation: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("workflow did not unblock after cancellation enabled the drain")
	}
}

func TestAdjudicationNumericPortsWrap(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{"65536", 0},
		{"-1", 65535},
	} {
		var ports types.Ports
		if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != tc.want {
			t.Fatalf("unmarshal %s = %#v; want one container port %d", tc.input, ports, tc.want)
		}
	}
}

func TestAdjudicationURLParsersAcceptOutOfRangePort(t *testing.T) {
	var action types.HTTPGetAction
	if err := action.Unstring("http://localhost:70000/"); err != nil {
		t.Fatalf("HTTPGetAction rejected out-of-range port: %v", err)
	}
	var probe types.Probe
	if err := probe.Unstring("tcp://localhost:70000"); err != nil {
		t.Fatalf("Probe rejected out-of-range port: %v", err)
	}
	if action.Port != 65535 || probe.TCPSocket == nil || probe.TCPSocket.Port != 65535 {
		t.Fatalf("accepted port values = HTTP %d, TCP %#v; want saturated 65535", action.Port, probe.TCPSocket)
	}
}
