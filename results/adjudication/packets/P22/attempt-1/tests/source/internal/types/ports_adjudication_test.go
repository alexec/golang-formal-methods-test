package types

import (
	"encoding/json"
	"testing"
)

// These tests record the observed behavior of the two adjudicated decoder paths.
func TestAdjudicationPortsNumericScalarNarrowsOutOfRangeValues(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{input: `-1`, want: 65535},
		{input: `65536`, want: 0},
	} {
		var ports Ports
		if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
			t.Fatalf("json.Unmarshal(%s) unexpectedly returned an error: %v", tc.input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != tc.want {
			t.Fatalf("json.Unmarshal(%s) = %#v, want one narrowed port %d", tc.input, ports, tc.want)
		}
		t.Logf("%s was accepted and decoded as container port %d", tc.input, ports[0].ContainerPort)
	}
}

func TestAdjudicationPortsUnmarshalRetainsExistingEntries(t *testing.T) {
	ports := Ports{{ContainerPort: 1}}
	if err := json.Unmarshal([]byte(`["80"]`), &ports); err != nil {
		t.Fatalf("json.Unmarshal returned an error: %v", err)
	}
	if len(ports) != 2 || ports[0].ContainerPort != 1 || ports[1].ContainerPort != 80 || ports[1].HostPort != 80 {
		t.Fatalf("reused Ports decoded as %#v, want retained old entry plus new entry", ports)
	}
	t.Logf("reused Ports retained %d entries: %#v", len(ports), ports)
}
