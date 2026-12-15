package audit

import (
	"encoding/json"
	"testing"

	"github.com/kitproj/kit/internal/types"
)

// These tests intentionally characterize current behavior for the audit
// report. They do not modify production code.
func TestScalarPortOverflowIsSilentlyTruncated(t *testing.T) {
	var ports types.Ports
	err := json.Unmarshal([]byte(`70000`), &ports)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if got := ports[0].ContainerPort; got != 4464 {
		t.Fatalf("reproduction changed: got %d", got)
	}
	t.Logf("70000 accepted as container port %d", ports[0].ContainerPort)
}

func TestProbeOutOfRangePortIsSilentlyAccepted(t *testing.T) {
	var probe types.Probe
	err := json.Unmarshal([]byte(`"tcp://localhost:70000"`), &probe)
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if probe.TCPSocket == nil || probe.TCPSocket.Port != 65535 {
		t.Fatalf("reproduction changed: probe=%+v", probe.TCPSocket)
	}
	t.Logf("70000 accepted and probe port became %d", probe.TCPSocket.Port)
}

func TestObjectPortWithoutHostUsesEffectiveContainerPort(t *testing.T) {
	var p types.Port
	if err := json.Unmarshal([]byte(`{"containerPort":8080}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.HostPort != 0 || p.GetHostPort() != 8080 {
		t.Fatalf("unexpected port: %+v, effective=%d", p, p.GetHostPort())
	}
	t.Logf("raw HostPort=%d, effective HostPort=%d", p.HostPort, p.GetHostPort())
}

func TestPortsUnmarshalDoesNotClearExistingEntries(t *testing.T) {
	ports := types.Ports{{ContainerPort: 80}}
	if err := json.Unmarshal([]byte(`["443"]`), &ports); err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 || ports[0].ContainerPort != 80 || ports[1].ContainerPort != 443 {
		t.Fatalf("reproduction changed: %#v", ports)
	}
	t.Logf("unmarshal appended instead of replacing: %#v", ports)
}
