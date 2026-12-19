package types

import (
	"encoding/json"
	"testing"
)

func TestAdjudicationInvalidNumericPorts(t *testing.T) {
	var ports Ports
	if err := json.Unmarshal([]byte(`65536`), &ports); err != nil {
		t.Fatalf("Unmarshal(65536) error = %v, want nil (to demonstrate acceptance)", err)
	}
	if len(ports) != 1 || ports[0].ContainerPort != 0 {
		t.Fatalf("Unmarshal(65536) = %#v, want one port narrowed to 0", ports)
	}

	var negative Ports
	if err := json.Unmarshal([]byte(`-1`), &negative); err != nil {
		t.Fatalf("Unmarshal(-1) error = %v, want nil (to demonstrate acceptance)", err)
	}
	if len(negative) != 1 || negative[0].ContainerPort != 65535 {
		t.Fatalf("Unmarshal(-1) = %#v, want one port narrowed to 65535", negative)
	}
}

func TestAdjudicationInvalidProbePort(t *testing.T) {
	var probe Probe
	if err := probe.Unstring("tcp://localhost:65536"); err != nil {
		t.Fatalf("Probe.Unstring error = %v, want nil (to demonstrate swallowed port error)", err)
	}
	if probe.TCPSocket == nil || probe.TCPSocket.Port != 65535 {
		t.Fatalf("Probe = %#v, want TCP port saturated to 65535", probe)
	}
}

func TestAdjudicationInvalidHTTPGetPort(t *testing.T) {
	var action HTTPGetAction
	if err := action.Unstring("http://localhost:65536/path"); err != nil {
		t.Fatalf("HTTPGetAction.Unstring error = %v, want nil (to demonstrate swallowed port error)", err)
	}
	if action.Port != 65535 {
		t.Fatalf("HTTPGetAction = %#v, want port saturated to 65535", action)
	}
}
