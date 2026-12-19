package types

import (
	"encoding/json"
	"testing"
)

func TestAdjudicationNumericPortShorthandWrapsOutsideUint16(t *testing.T) {
	for _, input := range []string{"65536", "-1"} {
		var ports Ports
		if err := json.Unmarshal([]byte(input), &ports); err != nil {
			t.Fatalf("json.Unmarshal(%s) returned %v, want acceptance to demonstrate defect", input, err)
		}
		if len(ports) != 1 {
			t.Fatalf("json.Unmarshal(%s) made %d ports, want 1", input, len(ports))
		}
		t.Logf("%s accepted as container port %d", input, ports[0].ContainerPort)
	}
}

func TestAdjudicationStringPortParserRejectsTargetExamples(t *testing.T) {
	for _, input := range []string{":8080", "70000:80"} {
		var port Port
		if err := port.Unstring(input); err == nil {
			t.Fatalf("Port.Unstring(%q) returned nil, want an error", input)
		}
	}
}
