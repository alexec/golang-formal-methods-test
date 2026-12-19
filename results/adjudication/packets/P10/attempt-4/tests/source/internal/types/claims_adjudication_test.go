package types

import (
	"encoding/json"
	"testing"
)

// These tests record the behavior observed while adjudicating CLAIMS.md.
// They intentionally assert the snapshot's current behavior.
func TestClaim1NumericPortsAcceptInvalidValuesObserved(t *testing.T) {
	cases := []struct {
		input string
		want  uint16
	}{
		{"70000", 4464},
		{"-1", 65535},
		{"null", 0},
	}

	for _, tc := range cases {
		var ports Ports
		if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
			t.Fatalf("Unmarshal(%s) returned an error: %v", tc.input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != tc.want {
			t.Fatalf("Unmarshal(%s) = %#v, want one port with container port %d", tc.input, ports, tc.want)
		}
	}
}

func TestClaim2PortsUnmarshalAppendsObserved(t *testing.T) {
	var ports Ports
	if err := json.Unmarshal([]byte(`["80"]`), &ports); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`["443"]`), &ports); err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 || ports[0].ContainerPort != 80 || ports[1].ContainerPort != 443 {
		t.Fatalf("reused Ports after two unmarshals = %#v, want stale 80 followed by 443", ports)
	}
}
