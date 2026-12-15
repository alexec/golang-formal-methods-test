package types

import (
	"encoding/json"
	"testing"
)

// TestAuditNumericPortRange documents the scalar shorthand accepted by Ports.
// A successful parse must reject values outside uint16.
func TestAuditNumericPortRange(t *testing.T) {
	for _, input := range []string{`65536`, `-1`} {
		var ports Ports
		err := json.Unmarshal([]byte(input), &ports)
		if err == nil {
			t.Errorf("json.Unmarshal(%s) succeeded with %#v; expected uint16 range error", input, ports)
		}
	}
}

func TestAuditProbeAndHTTPPortErrors(t *testing.T) {
	var action HTTPGetAction
	if err := action.Unstring("http://localhost:70000/path"); err == nil {
		t.Error("HTTPGetAction accepted out-of-range port")
	}
	var probe Probe
	if err := probe.Unstring("http://localhost:70000/path"); err == nil {
		t.Error("Probe accepted out-of-range port")
	}
}
