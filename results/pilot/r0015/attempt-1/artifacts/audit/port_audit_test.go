package audit

import (
	"encoding/json"
	"testing"

	"github.com/kitproj/kit/internal/types"
)

// These tests record the contract expected of a port decoder. They are
// intentionally written as failing probes when the implementation violates
// that contract; see REPORT.md for the captured output.
func TestPortAudit_NumericPortsMustBeUint16(t *testing.T) {
	for _, input := range []string{`-1`, `65536`, `999999999999999999999`} {
		var p types.Ports
		if err := json.Unmarshal([]byte(input), &p); err == nil {
			t.Errorf("json port %s was accepted as %#v; expected range error", input, p)
		}
	}
}

func TestPortAudit_WhitespaceObjectMustDecode(t *testing.T) {
	var p types.Port
	if err := json.Unmarshal([]byte(" {\"containerPort\":80,\"hostPort\":8080}"), &p); err != nil {
		t.Fatalf("valid whitespace-prefixed object rejected: %v", err)
	}
}

func TestPortAudit_WhitespaceArrayMustDecode(t *testing.T) {
	var p types.Ports
	if err := json.Unmarshal([]byte(" [\"80:8080\"]"), &p); err != nil {
		t.Fatalf("valid whitespace-prefixed array rejected: %v", err)
	}
}

func TestPortAudit_ArrayDecodeMustReplacePreviousValue(t *testing.T) {
	p := types.Ports{{ContainerPort: 1}}
	if err := json.Unmarshal([]byte(`["80"]`), &p); err != nil {
		t.Fatal(err)
	}
	if len(p) != 1 || p[0].ContainerPort != 80 {
		t.Errorf("second decode retained stale ports: %#v", p)
	}
}
