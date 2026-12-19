package types

import (
	"encoding/json"
	"testing"
)

func TestAdjudicationPortsNumericOverflowWraps(t *testing.T) {
	for input, want := range map[string]uint16{
		"70000": 4464,
		"-1":    65535,
	} {
		var ports Ports
		if err := json.Unmarshal([]byte(input), &ports); err != nil {
			t.Fatalf("json.Unmarshal(%s): %v", input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != want {
			t.Fatalf("json.Unmarshal(%s) produced %#v, want one port %d", input, ports, want)
		}
	}
}

func TestAdjudicationProbeInvalidPortIsAccepted(t *testing.T) {
	var probe Probe
	if err := probe.Unstring("tcp://localhost:65536"); err != nil {
		t.Fatalf("Probe.Unstring returned %v for a URL with an invalid explicit port", err)
	}
	if probe.TCPSocket == nil || probe.TCPSocket.Port != 65535 {
		t.Fatalf("Probe.Unstring produced %#v (TCP port %d), want accepted saturated port 65535", probe, probe.TCPSocket.Port)
	}
}
