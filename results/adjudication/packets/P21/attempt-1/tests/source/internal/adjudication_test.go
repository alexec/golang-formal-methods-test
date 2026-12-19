package internal

import (
	"context"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

// chdirForAdjudication confines RunSubgraph's relative log directory to a
// temporary directory. These tests deliberately do not run in parallel.
func chdirForAdjudication(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	originalPWD := os.Getenv("PWD")
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Setenv("PWD", dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(original)
		_ = os.Setenv("PWD", originalPWD)
	})
	return dir
}

func TestAdjudicationDuplicateChildDispatch(t *testing.T) {
	dir := chdirForAdjudication(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("readiness-probe reproduction requires a local TCP listener: %v", err)
	}
	defer listener.Close()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)

	wf := &types.Workflow{Tasks: types.Tasks{
		"service": {
			Type:    types.TaskTypeService,
			Command: types.Strings{"sh", "-c", "sleep 2"},
			Ports:   types.Ports{{ContainerPort: port, HostPort: port}},
			ReadinessProbe: &types.Probe{
				TCPSocket:           &types.TCPSocketAction{Port: port},
				InitialDelaySeconds: 1,
				PeriodSeconds:       1,
			},
		},
		"child": {
			Dependencies: types.Strings{"service"},
			WorkingDir:   dir,
			Command:      types.Strings{"sh", "-c", "printf x >> runs"},
		},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"child"}, nil)
	}()

	deadline := time.After(9 * time.Second)
	for {
		data, _ := os.ReadFile(filepath.Join(dir, "runs"))
		if len(data) >= 2 {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("RunSubgraph returned %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("RunSubgraph did not finish after cancellation")
			}
			return
		}
		select {
		case <-deadline:
			t.Fatalf("child ran %d times; want at least twice", len(data))
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestAdjudicationStallCallbackCanOverwriteCompletion(t *testing.T) {
	node := &TaskNode{Phase: "running"}
	observed := make(chan string, 1)
	commit := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		// This is the phase-check and update sequence in run.go's timer
		// callback, with a gate at its otherwise schedulable midpoint.
		phase := node.getPhase()
		observed <- phase
		<-commit
		if phase == "starting" || phase == "running" {
			node.setStatus("stalled", "no output")
		}
	}()
	if phase := <-observed; phase != "running" {
		t.Fatalf("timer observed %q", phase)
	}
	node.setStatus("succeeded", "")
	close(commit)
	wg.Wait()
	if got := node.getPhase(); got != "stalled" {
		t.Fatalf("final phase = %q; want stalled after stale timer callback", got)
	}
}

func TestAdjudicationUIOffDoesNotPreventThirtyFourNoopJobsCompleting(t *testing.T) {
	chdirForAdjudication(t)
	tasks := make(types.Tasks, 34)
	names := make([]string, 0, 34)
	for i := range 34 {
		name := "job-" + strconv.Itoa(i)
		tasks[name] = types.Task{}
		names = append(names, name)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), &types.Workflow{Tasks: tasks}, names, nil)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunSubgraph returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("34 jobs with UI disabled did not complete")
	}
}

func TestAdjudicationPortParsingClaims(t *testing.T) {
	for _, input := range []string{"abc:123", ":8080", "70000:80"} {
		var port types.Port
		if err := port.Unstring(input); err != nil {
			t.Fatalf("Unstring(%q) returned %v; want malformed first component accepted", input, err)
		}
		if input != "70000:80" && port.ContainerPort != 0 {
			t.Fatalf("Unstring(%q) container port = %d; want 0", input, port.ContainerPort)
		}
	}

	var ports types.Ports
	if err := ports.UnmarshalJSON([]byte("65536")); err != nil {
		t.Fatalf("numeric ports unmarshal returned %v", err)
	}
	if len(ports) != 1 || ports[0].ContainerPort != 0 {
		t.Fatalf("numeric ports result = %#v; want one wrapped port 0", ports)
	}

}
