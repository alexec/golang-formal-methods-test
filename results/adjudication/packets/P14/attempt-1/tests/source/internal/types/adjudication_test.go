package types

import (
	"encoding/json"
	"testing"
)

// These tests record the observed behavior used for the adjudication.
func TestAdjudicationPortsScalarWrapsAndAppends(t *testing.T) {
	p := Ports{{ContainerPort: 80}}
	if err := json.Unmarshal([]byte("65536"), &p); err != nil {
		t.Fatalf("scalar unmarshal returned error: %v", err)
	}
	if len(p) != 2 || p[1].ContainerPort != 0 {
		t.Fatalf("got %#v; want existing port followed by wrapped port 0", p)
	}
}

func TestAdjudicationPortsArrayAppends(t *testing.T) {
	p := Ports{{ContainerPort: 80}}
	if err := json.Unmarshal([]byte(`["443"]`), &p); err != nil {
		t.Fatalf("array unmarshal returned error: %v", err)
	}
	if len(p) != 2 || p[0].ContainerPort != 80 || p[1].ContainerPort != 443 {
		t.Fatalf("got %#v; want old port retained and 443 appended", p)
	}
}

func TestAdjudicationProbeOutOfRangePortIsAccepted(t *testing.T) {
	var p Probe
	if err := p.Unstring("tcp://localhost:65536"); err != nil {
		t.Fatalf("Unstring returned error: %v", err)
	}
	if p.TCPSocket == nil || p.TCPSocket.Port != 65535 {
		t.Fatalf("got %#v; want accepted overflow clamped to port 65535", p)
	}
}

func TestAdjudicationEmptyPortArrayDecodesToNil(t *testing.T) {
	var p Ports
	if err := json.Unmarshal([]byte(`[]`), &p); err != nil {
		t.Fatal(err)
	}
	if p != nil {
		t.Fatalf("JSON [] decoded to non-nil Ports: %#v", p)
	}
}
