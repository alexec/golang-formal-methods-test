package types

import (
	"encoding/json"
	"testing"
)

func TestAdjudicationOutOfRangeProbePortsAreAccepted(t *testing.T) {
	var probe Probe
	if err := json.Unmarshal([]byte(`"tcp://localhost:99999"`), &probe); err != nil {
		t.Fatalf("invalid probe port unexpectedly rejected: %v", err)
	}
	if probe.TCPSocket == nil || probe.TCPSocket.Port != 65535 {
		t.Fatalf("probe = %#v, want saturated TCP port 65535 after accepted invalid port", probe)
	}

	var action HTTPGetAction
	if err := action.Unstring("http://localhost:99999"); err != nil {
		t.Fatalf("invalid HTTP probe port unexpectedly rejected: %v", err)
	}
	if action.Port != 65535 {
		t.Fatalf("HTTP action port = %d, want saturated 65535 after accepted invalid port", action.Port)
	}
	if err := action.Unstring("http://localhost:not-a-port"); err == nil {
		t.Fatal("non-numeric URL port unexpectedly accepted")
	}
}

func TestAdjudicationNumericPortsOverflowUint16(t *testing.T) {
	var ports Ports
	if err := json.Unmarshal([]byte(`70000`), &ports); err != nil {
		t.Fatalf("out-of-range numeric port unexpectedly rejected: %v", err)
	}
	if len(ports) != 1 || ports[0].ContainerPort != 4464 {
		t.Fatalf("ports = %#v, want truncated container port 4464", ports)
	}
}
