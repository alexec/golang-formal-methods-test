package types

import (
	"encoding/json"
	"testing"
)

// This records the concrete behavior evaluated by the adjudication: numeric
// Ports values outside uint16 are accepted and converted modulo 2^16.
func TestAdjudicationNumericJSONPortsWrapInsteadOfRejecting(t *testing.T) {
	cases := []struct {
		input string
		want  uint16
	}{
		{input: `65536`, want: 0},
		{input: `-1`, want: 65535},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			var ports Ports
			if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
				t.Fatalf("json.Unmarshal(%s) returned error: %v", tc.input, err)
			}
			if len(ports) != 1 || ports[0].ContainerPort != tc.want {
				t.Fatalf("json.Unmarshal(%s) produced %#v; want one container port %d", tc.input, ports, tc.want)
			}
		})
	}
}

// Arrays take the separate []Port decoding path. This distinguishes the
// actual scalar trigger above from the bracketed examples in the claim.
func TestAdjudicationNumericJSONPortArraysRejectOutOfRangeValues(t *testing.T) {
	for _, input := range []string{`[65536]`, `[-1]`} {
		t.Run(input, func(t *testing.T) {
			var ports Ports
			if err := json.Unmarshal([]byte(input), &ports); err == nil {
				t.Fatalf("json.Unmarshal(%s) unexpectedly succeeded", input)
			}
		})
	}
}
