package types

import (
	"encoding/json"
	"testing"
)

// These tests record the concrete decoder behavior used for adjudication.
func TestAdjudicationNumericPortsAcceptInvalidValues(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{"70000", 4464},
		{"-1", 65535},
		{"null", 0},
	} {
		var ports Ports
		if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
			t.Fatalf("Unmarshal(%s): %v", tc.input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != tc.want || ports[0].GetHostPort() != tc.want {
			t.Fatalf("Unmarshal(%s) = %#v, want one port with value %d", tc.input, ports, tc.want)
		}
	}
}

func TestAdjudicationPortsUnmarshalAppends(t *testing.T) {
	var ports Ports
	if err := json.Unmarshal([]byte(`["80"]`), &ports); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`["443"]`), &ports); err != nil {
		t.Fatal(err)
	}
	if len(ports) != 2 || ports[0].ContainerPort != 80 || ports[1].ContainerPort != 443 {
		t.Fatalf("reused Ports = %#v, want stale 80 followed by 443", ports)
	}
}

func TestAdjudicationContainerOnlyPortsKeepRawHostPortZero(t *testing.T) {
	for _, input := range []string{`8080`, `[{"containerPort":8080}]`} {
		var ports Ports
		if err := json.Unmarshal([]byte(input), &ports); err != nil {
			t.Fatalf("Unmarshal(%s): %v", input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != 8080 || ports[0].HostPort != 0 || ports[0].GetHostPort() != 8080 {
			t.Fatalf("Unmarshal(%s) = %#v, want raw host port 0 and effective port 8080", input, ports)
		}
	}
}
