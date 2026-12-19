package types

import (
	"encoding/json"
	"testing"
)

// These tests record the behaviors asserted by CLAIMS.md.  They deliberately
// assert the observed behavior rather than the intended validation policy.
func TestAdjudicationNumericPortsWrap(t *testing.T) {
	var ports Ports
	if err := json.Unmarshal([]byte(`65536`), &ports); err != nil {
		t.Fatalf("unmarshal unexpectedly rejected input: %v", err)
	}
	if len(ports) != 1 || ports[0].ContainerPort != 0 || ports[0].HostPort != 0 {
		t.Fatalf("got %#v, want one zero-valued port", ports)
	}
}

func TestAdjudicationProbePortClamps(t *testing.T) {
	var probe Probe
	if err := json.Unmarshal([]byte(`"http://localhost:70000/"`), &probe); err != nil {
		t.Fatalf("unmarshal unexpectedly rejected input: %v", err)
	}
	if probe.HTTPGet == nil || probe.HTTPGet.Port != 65535 {
		t.Fatalf("got %#v, want HTTP port 65535", probe)
	}
}

func TestAdjudicationLeadingWhitespaceIsStrippedBeforePortUnmarshal(t *testing.T) {
	var port Port
	if err := json.Unmarshal([]byte(` {"containerPort":80} `), &port); err != nil {
		t.Fatalf("encoding/json rejected valid whitespace-prefixed object: %v", err)
	}
	if port != (Port{ContainerPort: 80}) {
		t.Fatalf("got %#v, want container port 80", port)
	}

	// A direct call does fail, but this is not the claimed JSON-decoding path:
	// encoding/json removes surrounding whitespace before invoking UnmarshalJSON.
	if err := port.UnmarshalJSON([]byte(` {"containerPort":80} `)); err == nil {
		t.Fatal("direct raw call unexpectedly succeeded")
	}
}
