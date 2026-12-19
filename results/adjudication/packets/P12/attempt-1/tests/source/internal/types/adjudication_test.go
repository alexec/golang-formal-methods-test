package types

import (
	"encoding/json"
	"testing"
)

// These tests document the concrete behaviours examined for CLAIMS.md. They
// intentionally assert the snapshot's current (incorrect) acceptance.
func TestAdjudicationNumericScalarPortsAreNarrowed(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{`{"ports":65536}`, 0},
		{`{"ports":-1}`, 65535},
	} {
		var task Task
		if err := json.Unmarshal([]byte(tc.input), &task); err != nil {
			t.Fatalf("json.Unmarshal(%s): %v", tc.input, err)
		}
		if len(task.Ports) != 1 || task.Ports[0].ContainerPort != tc.want {
			t.Fatalf("json.Unmarshal(%s) ports = %#v, want one port with ContainerPort %d", tc.input, task.Ports, tc.want)
		}
	}
}

func TestAdjudicationNumericPortArrayIsRejected(t *testing.T) {
	var task Task
	if err := json.Unmarshal([]byte(`{"ports":[65536]}`), &task); err == nil {
		t.Fatal("numeric port array was accepted; expected Port.UnmarshalJSON to reject a number")
	}
}

func TestAdjudicationInvalidProbePortsAreSilentlySaturated(t *testing.T) {
	var tcp Probe
	if err := tcp.Unstring("tcp://localhost:65536"); err != nil {
		t.Fatalf("TCP probe rejected: %v", err)
	}
	if tcp.TCPSocket == nil || tcp.TCPSocket.Port != 65535 {
		t.Fatalf("TCP probe = %#v, want port 65535", tcp)
	}

	var httpProbe Probe
	if err := httpProbe.Unstring("http://localhost:65536"); err != nil {
		t.Fatalf("HTTP probe rejected: %v", err)
	}
	if httpProbe.HTTPGet == nil || httpProbe.HTTPGet.Port != 65535 || httpProbe.HTTPGet.GetPort() != 65535 {
		t.Fatalf("HTTP probe = %#v, effective port = %d; want stored and effective port 65535", httpProbe, httpProbe.HTTPGet.GetPort())
	}

	var action HTTPGetAction
	if err := action.Unstring("http://localhost:65536"); err != nil {
		t.Fatalf("HTTPGetAction rejected: %v", err)
	}
	if action.Port != 65535 || action.GetPort() != 65535 {
		t.Fatalf("HTTPGetAction = %#v, effective port = %d; want stored and effective port 65535", action, action.GetPort())
	}
}
