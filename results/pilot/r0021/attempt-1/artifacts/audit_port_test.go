package kit_audit

import (
	"encoding/json"
	"testing"

	"github.com/kitproj/kit/internal/types"
)

// These regression probes document the parser's acceptance boundary without
// changing production code.  They intentionally fail if invalid port numbers
// are accepted.
func TestPortJSONRejectsOutOfRangeNumbers(t *testing.T) {
	for _, input := range []string{`-1`, `65536`, `{"containerPort":65536}`} {
		var p types.Port
		if err := json.Unmarshal([]byte(input), &p); err == nil {
			t.Errorf("json port %s accepted as %#v", input, p)
		}
	}
}

func TestPortsJSONRejectsOutOfRangeNumbers(t *testing.T) {
	for _, input := range []string{`-1`, `65536`, `[-1]`, `[65536]`} {
		var p types.Ports
		if err := json.Unmarshal([]byte(input), &p); err == nil {
			t.Errorf("json ports %s accepted as %#v", input, p)
		}
	}
}

func TestExplicitServiceWithEmptyPortsIsReadyWithoutAProbe(t *testing.T) {
	task := types.Task{Type: types.TaskTypeService, Ports: types.Ports{}}
	if task.Ports == nil && task.GetReadinessProbe() == nil {
		t.Fatal("test setup unexpectedly produced nil ports")
	}
	// An explicit service with no ports has the same intended meaning as a
	// service whose ports field is omitted: it has no implicit readiness probe.
	// The scheduler nevertheless tests Ports != nil and marks this task
	// "starting" (internal/run.go:452-457), so a long-running task never makes
	// dependants ready.
	if task.GetReadinessProbe() != nil {
		t.Fatalf("empty port list unexpectedly created readiness probe: %#v", task.GetReadinessProbe())
	}
}

func TestPortsJSONReplacesExistingValue(t *testing.T) {
	p := types.Ports{{ContainerPort: 80}}
	if err := json.Unmarshal([]byte(`["443"]`), &p); err != nil {
		t.Fatal(err)
	}
	if len(p) != 1 || p[0].ContainerPort != 443 {
		t.Errorf("unmarshal appended instead of replacing: %#v", p)
	}
}

func TestProbeStringRejectsOutOfRangePort(t *testing.T) {
	var p types.Probe
	if err := p.Unstring("tcp://localhost:65536"); err == nil {
		t.Errorf("probe accepted out-of-range port as %#v", p)
	}
}
