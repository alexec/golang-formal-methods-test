package adjudication

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	kit "github.com/kitproj/kit/internal"
	"github.com/kitproj/kit/internal/types"
)

func TestClaim1NumericPortsAcceptInvalidValues(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{"70000", 4464},
		{"-1", 65535},
		{"null", 0},
	} {
		var ports types.Ports
		if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
			t.Fatalf("json.Unmarshal(%s): %v; expected it to be (incorrectly) accepted", tc.input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != tc.want {
			t.Fatalf("json.Unmarshal(%s) = %#v, want one port with container port %d", tc.input, ports, tc.want)
		}
	}
}

func TestClaim2PortsUnmarshalAppends(t *testing.T) {
	var ports types.Ports
	if err := json.Unmarshal([]byte(`["80"]`), &ports); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`["443"]`), &ports); err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 || ports[0].ContainerPort != 80 || ports[1].ContainerPort != 443 {
		t.Fatalf("reused Ports after two unmarshals = %#v, want stale 80 plus new 443", ports)
	}
}

func TestClaim3EmptyPortsFromJSONIsNilAndReleasesChild(t *testing.T) {
	var wf types.Workflow
	if err := json.Unmarshal([]byte(`{"tasks":{"svc":{"type":"Service","ports":[],"command":["/bin/sleep","30"]},"child":{"command":["/bin/sh","-c","echo child"] ,"dependencies":["svc"]}}}`), &wf); err != nil {
		t.Fatal(err)
	}
	if wf.Tasks["svc"].Ports != nil {
		t.Fatalf("ports: [] decoded as non-nil %#v; expected nil from the actual Ports unmarshaler", wf.Tasks["svc"].Ports)
	}

	dir := t.TempDir()
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldwd)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	grace := int32(0)
	wf.TerminationGracePeriodSeconds = &grace
	err = kit.RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), &wf, []string{"child"}, nil)
	if err != nil {
		t.Fatalf("RunSubgraph: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "logs", "child.log"))
	if err != nil {
		t.Fatalf("child did not run: %v", err)
	}
	if !strings.Contains(string(data), "child") {
		t.Fatalf("child log = %q, want child output", data)
	}
}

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

func TestClaim4RunningAnnouncementUsesRawZeroHostPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)

	dir := t.TempDir()
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldwd)

	grace := int32(0)
	wf := types.Workflow{TerminationGracePeriodSeconds: &grace, Tasks: types.Tasks{
		"web": {
			Type:    types.TaskTypeService,
			Command: types.Strings{"/bin/sleep", "30"},
			Ports:   types.Ports{{ContainerPort: port}},
			ReadinessProbe: &types.Probe{TCPSocket: &types.TCPSocketAction{Port: port},
				InitialDelaySeconds: 1, PeriodSeconds: 1, SuccessThreshold: 1},
		},
	}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var output lockedBuffer
	done := make(chan error, 1)
	go func() {
		done <- kit.RunSubgraph(ctx, cancel, 0, false, log.New(&output, "", 0), &wf, []string{"web"}, nil)
	}()

	deadline := time.After(8 * time.Second)
	for !strings.Contains(output.String(), "http://localhost:0") {
		select {
		case err := <-done:
			t.Fatalf("RunSubgraph returned before announcement: %v; logs: %s", err, output.String())
		case <-deadline:
			t.Fatalf("did not observe localhost:0; logs: %s", output.String())
		case <-time.After(20 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunSubgraph after cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunSubgraph did not stop after cancellation")
	}
}
