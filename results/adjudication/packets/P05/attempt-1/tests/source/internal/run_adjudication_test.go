package internal

import (
	"bytes"
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func zeroGrace() *int32 {
	x := int32(0)
	return &x
}

func runForAdjudication(ctx context.Context, cancel context.CancelFunc, wf *types.Workflow, names []string, out io.Writer) <-chan error {
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(out, "", 0), wf, names, nil)
	}()
	return done
}

func waitFor(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition did not become true")
}

func TestAdjudicationZeroHostPortHasDifferentRawAndEffectiveValues(t *testing.T) {
	p := types.Port{ContainerPort: 8080}
	if p.HostPort != 0 {
		t.Fatalf("raw HostPort = %d, want 0", p.HostPort)
	}
	if p.GetHostPort() != 8080 {
		t.Fatalf("effective host port = %d, want 8080", p.GetHostPort())
	}
}

func TestAdjudicationServiceWithoutPortsQueuesChildBeforeReadiness(t *testing.T) {
	tmp := t.TempDir()
	marker := filepath.Join(tmp, "child-ran")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wf := &types.Workflow{
		TerminationGracePeriodSeconds: zeroGrace(),
		Tasks: types.Tasks{
			"svc": {
				Type:           types.TaskTypeService,
				Command:        []string{"sh", "-c", "sleep 30"},
				ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 1}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1},
			},
			"after": {
				Command:      []string{"sh", "-c", "echo child"},
				Log:          marker,
				Dependencies: []string{"svc"},
			},
		},
	}
	done := runForAdjudication(ctx, cancel, wf, []string{"after"}, io.Discard)
	waitFor(t, 700*time.Millisecond, func() bool {
		data, err := os.ReadFile(marker)
		return err == nil && strings.Contains(string(data), "child")
	})
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunSubgraph did not return after cancellation")
	}
}

func TestAdjudicationProbeFailureBecomesCancelledAndDoesNotRestart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logs := &lockedBuffer{}
	wf := &types.Workflow{
		TerminationGracePeriodSeconds: zeroGrace(),
		Tasks: types.Tasks{"svc": {
			Type:          types.TaskTypeService,
			Command:       []string{"sh", "-c", "sleep 30"},
			RestartPolicy: "Always",
			LivenessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 1}, InitialDelaySeconds: 1, PeriodSeconds: 1, FailureThreshold: 1},
		}},
	}
	done := runForAdjudication(ctx, cancel, wf, []string{"svc"}, logs)
	waitFor(t, 3*time.Second, func() bool {
		return strings.Contains(logs.String(), "liveness probe failed") && strings.Contains(logs.String(), "(cancelled)")
	})
	time.Sleep(3500 * time.Millisecond)
	if strings.Contains(logs.String(), "restarting") {
		t.Fatalf("task restarted after probe failure:\n%s", logs.String())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunSubgraph did not return after cancellation")
	}
}
