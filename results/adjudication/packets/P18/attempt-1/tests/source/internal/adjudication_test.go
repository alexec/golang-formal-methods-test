package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// These focused tests are evidence for the adjudication, not product tests.

func TestAdjudicationNumericPortsWrap(t *testing.T) {
	var ports types.Ports
	if err := json.Unmarshal([]byte(`70000`), &ports); err != nil {
		t.Fatalf("unmarshal numeric port: %v", err)
	}
	if len(ports) != 1 || ports[0].ContainerPort != 4464 {
		t.Fatalf("70000 decoded as %#v, want container port 4464", ports)
	}
	if err := json.Unmarshal([]byte(`-1`), &ports); err != nil {
		t.Fatalf("unmarshal negative numeric port: %v", err)
	}
	if ports[1].ContainerPort != 65535 {
		t.Fatalf("-1 decoded as %#v, want container port 65535", ports[1])
	}
}

func TestAdjudicationPortsDecodeAppends(t *testing.T) {
	ports := types.Ports{{ContainerPort: 80}}
	if err := json.Unmarshal([]byte(`["8080"]`), &ports); err != nil {
		t.Fatalf("unmarshal ports: %v", err)
	}
	if got := fmt.Sprint(ports); !strings.Contains(got, "80") || len(ports) != 2 || ports[1].ContainerPort != 8080 {
		t.Fatalf("ports after replacement decode = %#v, want only 8080", ports)
	}
}

func TestAdjudicationLowercaseJobLetsChildRunBeforeItCompletes(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	buildDone := filepath.Join(dir, "build-done")
	published := filepath.Join(dir, "published")
	trigger := filepath.Join(dir, "trigger")
	if err := os.WriteFile(trigger, nil, 0600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	zero := int32(0)
	wf := &types.Workflow{
		TerminationGracePeriodSeconds: &zero,
		Tasks: types.Tasks{
			"build": {
				Type:    types.TaskType("job"), // documented spelling
				Command: types.Strings{"sh", "-c", "sleep 4; touch " + buildDone},
			},
			"publish": {
				Dependencies: types.Strings{"build"},
				Watch:        types.Strings{trigger},
				Command:      types.Strings{"sh", "-c", "touch " + published},
			},
		},
	}

	done := runWorkflow(t, ctx, cancel, wf, []string{"publish"})
	// The watcher emits a plain scheduler event while build is still running.
	time.Sleep(150 * time.Millisecond)
	if err := os.WriteFile(trigger, []byte("change"), 0600); err != nil {
		cancel()
		<-done
		t.Fatal(err)
	}
	if !waitForFile(published, 2500*time.Millisecond) {
		cancel()
		<-done
		t.Fatal("publish did not run")
	}
	if _, err := os.Stat(buildDone); !os.IsNotExist(err) {
		cancel()
		<-done
		t.Fatalf("publish ran only after build completed; build marker stat err = %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("RunSubgraph: %v", err)
	}
}

func TestAdjudicationNoPortServiceQueuesChildBeforeReadiness(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	published := filepath.Join(dir, "published")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	zero := int32(0)
	wf := &types.Workflow{
		TerminationGracePeriodSeconds: &zero,
		Tasks: types.Tasks{
			"api": {
				Type:    types.TaskTypeService,
				Command: types.Strings{"sh", "-c", "sleep 10"},
				ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 1},
					PeriodSeconds: 1, FailureThreshold: 20},
			},
			"client": {
				Dependencies: types.Strings{"api"},
				Command:      types.Strings{"sh", "-c", "touch " + published},
			},
		},
	}

	done := runWorkflow(t, ctx, cancel, wf, []string{"client"})
	if !waitForFile(published, 500*time.Millisecond) {
		cancel()
		<-done
		t.Fatal("client did not run before the first (one-second-delayed) readiness probe")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("RunSubgraph: %v", err)
	}
}

func TestAdjudicationDefaultHostPortHasRawZero(t *testing.T) {
	p := types.Port{ContainerPort: 8080}
	if p.HostPort != 0 || p.GetHostPort() != 8080 {
		t.Fatalf("raw/effective port = %d/%d, want 0/8080", p.HostPort, p.GetHostPort())
	}
}

func runWorkflow(t *testing.T, ctx context.Context, cancel context.CancelFunc, wf *types.Workflow, tasks []string) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, tasks, nil)
	}()
	return done
}

func waitForFile(path string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}
