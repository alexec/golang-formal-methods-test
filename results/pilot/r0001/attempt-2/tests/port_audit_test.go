package types

import (
	"encoding/json"
	"testing"
)

func TestAuditNumericPortsRequireUint16(t *testing.T) {
	for _, input := range []string{`-1`, `65536`} {
		var ports Ports
		if err := json.Unmarshal([]byte(input), &ports); err == nil {
			t.Errorf("json port %s was accepted as %#v; uint16 range should be enforced", input, ports)
		}
	}
}

func TestAuditStringPortsRejectOutOfRangeComponents(t *testing.T) {
	for _, input := range []string{`"65536"`, `"1:65536"`, `"-1"`, `"1:-1"`} {
		var ports Ports
		if err := json.Unmarshal([]byte(input), &ports); err == nil {
			t.Errorf("string port %s was accepted as %#v", input, ports)
		}
	}
}

func TestAuditProbePortParsingRejectsInvalidPort(t *testing.T) {
	for _, input := range []string{`"tcp://localhost:notaport"`, `"tcp://localhost:65536"`} {
		var probe Probe
		if err := json.Unmarshal([]byte(input), &probe); err == nil {
			t.Errorf("probe port %s was accepted as %#v", input, probe)
		}
	}
}
