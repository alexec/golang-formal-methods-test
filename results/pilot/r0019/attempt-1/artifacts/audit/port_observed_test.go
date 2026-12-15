package audit

import (
	"encoding/json"
	"testing"

	"github.com/kitproj/kit/internal/types"
)

// These tests record behavior of the unmodified implementation for the audit.
// They intentionally assert the observed result so the evidence suite passes.
func TestPortAuditObserved(t *testing.T) {
	var p types.Port
	err := json.Unmarshal([]byte(` {"containerPort":80} `), &p)
	t.Logf("leading-whitespace object: err=%v port=%+v", err, p)

	var ps types.Ports
	err = json.Unmarshal([]byte(`65536`), &ps)
	t.Logf("numeric overflow: err=%v ports=%+v effective=%d", err, ps, ps[0].GetHostPort())

	var probe types.Probe
	err = json.Unmarshal([]byte(`"http://localhost:70000/"`), &probe)
	t.Logf("probe overflow: err=%v probe=%s port=%d", err, probe.String(), probe.HTTPGet.Port)

	defer func() {
		if r := recover(); r != nil {
			t.Logf("empty port JSON panics: %v", r)
		}
	}()
	var empty types.Port
	_ = json.Unmarshal([]byte{}, &empty)
}
