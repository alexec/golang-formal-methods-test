package audit_test

import (
	"encoding/json"
	"testing"

	"github.com/kitproj/kit/internal/types"
)

// This is an executable observation of the current parser. The workflow-level
// numeric shorthand is converted through int and then uint16 without range
// checking, so 65536 is accepted and becomes port 0.
func TestNumericPortOverflowObservation(t *testing.T) {
	var ports types.Ports
	if err := json.Unmarshal([]byte("65536"), &ports); err != nil {
		t.Fatalf("unexpected parser error: %v", err)
	}
	if len(ports) != 1 || ports[0].ContainerPort != 0 {
		t.Fatalf("observation changed: %#v", ports)
	}
}
