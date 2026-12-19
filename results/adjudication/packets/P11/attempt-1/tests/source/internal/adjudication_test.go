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

func TestAdjudicationNumericPortsAreNarrowed(t *testing.T) {
	for _, input := range []string{"-1", "65536"} {
		var ports types.Ports
		if err := json.Unmarshal([]byte(input), &ports); err != nil {
			t.Fatalf("Unmarshal(%s): %v, want acceptance to demonstrate the defect", input, err)
		}
		if len(ports) != 1 {
			t.Fatalf("Unmarshal(%s) produced %d ports, want 1", input, len(ports))
		}
		t.Logf("%s was accepted as container port %d", input, ports[0].ContainerPort)
	}
}

func TestAdjudicationProbePortOverflowIsAccepted(t *testing.T) {
	var probe types.Probe
	if err := json.Unmarshal([]byte(`"tcp://localhost:65536"`), &probe); err != nil {
		t.Fatalf("Unmarshal: %v, want acceptance to demonstrate the defect", err)
	}
	if probe.TCPSocket == nil || probe.TCPSocket.Port != 65535 {
		t.Fatalf("got %#v, want TCP probe with truncated port 65535", probe)
	}
}

func TestAdjudicationServiceNotificationsDispatchChildTwice(t *testing.T) {
	workdir := t.TempDir()
	t.Chdir(workdir)
	grace := int32(0)
	wf := &types.Workflow{Tasks: types.Tasks{
		"parent": {
			Type:          types.TaskTypeService,
			Sh:            "sleep 1",
			WorkingDir:    workdir,
			RestartPolicy: "Never",
		},
		"child": {
			Sh:           "printf x >> starts; sleep 3",
			WorkingDir:   workdir,
			Dependencies: types.Strings{"parent"},
		},
	}, TerminationGracePeriodSeconds: &grace}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := RunSubgraph(ctx, cancel, 0, false, log.New(io.Discard, "", 0), wf, []string{"child"}, nil); err != nil {
		t.Fatalf("RunSubgraph: %v", err)
	}
	starts, err := os.ReadFile(filepath.Join(workdir, "starts"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(starts), "x"); got != 2 {
		t.Fatalf("child starts = %d (%q), want 2: service-ready and parent-success notifications dispatched it separately", got, starts)
	}
}
