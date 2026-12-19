package types

import (
	"encoding/json"
	"testing"
)

// This test records the concrete inputs from CLAIMS.md.  It deliberately
// asserts the current (incorrect) acceptance so the adjudication evidence is
// executable against this snapshot.
func TestAdjudicationNumericPortsOutsideUint16AreAccepted(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{input: `{"ports":65536}`, want: 0},
		{input: `{"ports":-1}`, want: 65535},
	} {
		var got Task
		if err := json.Unmarshal([]byte(tc.input), &got); err != nil {
			t.Fatalf("json.Unmarshal(%s) returned error: %v", tc.input, err)
		}
		if len(got.Ports) != 1 || got.Ports[0].ContainerPort != tc.want {
			t.Fatalf("json.Unmarshal(%s) = %#v; want one port with container port %d", tc.input, got.Ports, tc.want)
		}
	}
}
