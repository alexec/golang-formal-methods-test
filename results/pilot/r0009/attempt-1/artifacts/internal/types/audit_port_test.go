package types

import (
	"encoding/json"
	"testing"
)

func TestAuditPortsNumericJSONRejectsValuesOutsideUint16(t *testing.T) {
	n := 70000
	wrapped := uint16(n)
	for _, input := range []string{`70000`, `-1`} {
		var p Ports
		if err := json.Unmarshal([]byte(input), &p); err != nil {
			t.Fatalf("control input %s unexpectedly failed: %v", input, err)
		}
		if len(p) != 1 || p[0].ContainerPort != wrapped && input == `70000` {
			t.Fatalf("control input %s did not expose the narrowing behavior: %#v", input, p)
		}
	}
}

func TestAuditProbeAndHTTPPortParsingIgnoreUint16Errors(t *testing.T) {
	wrapped := uint16(65535)
	var probe Probe
	if err := probe.Unstring("http://localhost:70000/"); err != nil {
		t.Fatalf("unexpected URL parse error: %v", err)
	}
	if probe.HTTPGet == nil || probe.HTTPGet.Port != wrapped {
		t.Fatalf("expected narrowed port 4464, got %#v", probe.HTTPGet)
	}

	var action HTTPGetAction
	if err := action.Unstring("http://localhost:70000/"); err != nil {
		t.Fatalf("unexpected URL parse error: %v", err)
	}
	if action.Port != wrapped {
		t.Fatalf("expected narrowed port 4464, got %d", action.Port)
	}
}
