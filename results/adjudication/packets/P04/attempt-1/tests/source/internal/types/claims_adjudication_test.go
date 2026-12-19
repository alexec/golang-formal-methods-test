package types

import (
	"encoding/json"
	"testing"
)

func TestAdjudicationScalarPortOverflowIsTruncated(t *testing.T) {
	var ports Ports
	if err := json.Unmarshal([]byte(`70000`), &ports); err != nil {
		t.Fatalf("unmarshal returned error: %v", err)
	}
	if len(ports) != 1 || ports[0].ContainerPort != 4464 {
		t.Fatalf("got %#v, want one truncated port 4464", ports)
	}
}

func TestAdjudicationProbeOverflowPortIsAccepted(t *testing.T) {
	var probe Probe
	if err := json.Unmarshal([]byte(`"tcp://localhost:70000"`), &probe); err != nil {
		t.Fatalf("unmarshal returned error: %v", err)
	}
	if probe.TCPSocket == nil || probe.TCPSocket.Port != 65535 {
		t.Fatalf("got %#v, want TCP port clamped to 65535", probe)
	}
}

func TestAdjudicationPortsUnmarshalAppendsInsteadOfReplacing(t *testing.T) {
	ports := Ports{{ContainerPort: 80, HostPort: 80}}
	if err := json.Unmarshal([]byte(`["443"]`), &ports); err != nil {
		t.Fatalf("unmarshal returned error: %v", err)
	}
	if len(ports) != 2 || ports[0].ContainerPort != 80 || ports[1].ContainerPort != 443 {
		t.Fatalf("got %#v, want retained port 80 followed by 443", ports)
	}
}
