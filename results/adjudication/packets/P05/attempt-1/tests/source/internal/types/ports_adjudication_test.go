package types

import (
	"encoding/json"
	"testing"
)

func TestAdjudicationPortsNumericWrappingAndNull(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{`65536`, 0},
		{`-1`, 65535},
		{`null`, 0},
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
