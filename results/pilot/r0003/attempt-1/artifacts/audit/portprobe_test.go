package audit

import (
	"encoding/json"
	"testing"

	"github.com/kitproj/kit/internal/types"
)

func TestObservedOutOfRangeJSONPort(t *testing.T) {
	for _, input := range []string{`[0]`, `[65536]`, `[-1]`} {
		var p types.Ports
		if err := json.Unmarshal([]byte(input), &p); err != nil {
			t.Fatalf("input %s unexpectedly rejected: %v", input, err)
		}
		t.Logf("input=%s parsed container=%d host=%d", input, p[0].ContainerPort, p[0].GetHostPort())
	}
}

func TestObservedInvalidProbePort(t *testing.T) {
	for _, input := range []string{"tcp://localhost:65536", "http://localhost:65536"} {
		var p types.Probe
		if err := p.Unstring(input); err != nil {
			t.Fatalf("input %s unexpectedly rejected: %v", input, err)
		}
		t.Logf("input=%s roundtrip=%s", input, p.String())
	}
}
