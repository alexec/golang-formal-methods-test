package types

import (
	"encoding/json"
	"testing"
)

// These tests deliberately record the current behavior used to adjudicate
// CLAIMS.md; they do not assert the desired validation behavior.
func TestAdjudicationNumericPortShorthandWraps(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{"65536", 0},
		{"-1", 65535},
	} {
		var ports Ports
		if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
			t.Fatalf("json.Unmarshal(%s) returned an unexpected error: %v", tc.input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != tc.want {
			t.Fatalf("json.Unmarshal(%s) = %#v, want one port with container port %d", tc.input, ports, tc.want)
		}
	}
}

func TestAdjudicationHTTPGetActionOutOfRangePortIsAccepted(t *testing.T) {
	var action HTTPGetAction
	if err := action.Unstring("http://localhost:70000/path"); err != nil {
		t.Fatalf("Unstring returned an unexpected error: %v", err)
	}
	if action.Port != 65535 {
		t.Fatalf("parsed port = %d, want 65535 after ignored ParseUint range error", action.Port)
	}
}

func TestAdjudicationProbeOutOfRangePortIsAccepted(t *testing.T) {
	var probe Probe
	if err := probe.Unstring("http://localhost:70000/path"); err != nil {
		t.Fatalf("Unstring returned an unexpected error: %v", err)
	}
	if probe.HTTPGet == nil || probe.HTTPGet.Port != 65535 {
		t.Fatalf("parsed probe = %#v, want an HTTP probe with port 65535", probe)
	}
}

func TestAdjudicationPortUnstringRejectsTheTargetT4Example(t *testing.T) {
	var port Port
	if err := port.Unstring("70000:80"); err == nil {
		t.Fatal("Port.Unstring accepted an out-of-range container port")
	}
}
