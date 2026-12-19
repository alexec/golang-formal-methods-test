package types

import (
	"encoding/json"
	"testing"
)

// These focused reproductions document the configuration-decoding behavior
// assessed in CLAIMS.md.  They are intentionally not fixes.
func TestAdjudicationNumericPortsWrap(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{`65536`, 0},
		{`-1`, 65535},
	} {
		var ports Ports
		if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
			t.Fatalf("Unmarshal(%s): %v", tc.input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != tc.want {
			t.Fatalf("Unmarshal(%s) = %#v, want one port %d", tc.input, ports, tc.want)
		}
	}
}

func TestAdjudicationPortsReuseAppends(t *testing.T) {
	var ports Ports
	if err := json.Unmarshal([]byte(`["80"]`), &ports); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`["81"]`), &ports); err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 || ports[0].ContainerPort != 80 || ports[1].ContainerPort != 81 {
		t.Fatalf("reused Ports = %#v, want stale 80 followed by 81", ports)
	}
}

func TestAdjudicationTCPProbeMissingPortAccepted(t *testing.T) {
	var probe Probe
	if err := json.Unmarshal([]byte(`"tcp://localhost"`), &probe); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if probe.TCPSocket == nil || probe.TCPSocket.Port != 0 {
		t.Fatalf("probe = %#v, want TCP port 0", probe)
	}
}
