package audit_test

import (
	"testing"

	"github.com/kitproj/kit/internal/types"
)

func TestAuditPortParserRejectsInvalidComponents(t *testing.T) {
	for _, input := range []string{"nope:80", "80:nope"} {
		var p types.Port
		if err := p.Unstring(input); err == nil {
			t.Errorf("Unstring(%q) accepted an invalid uint16 component and produced %#v", input, p)
		}
	}
}

func TestAuditHTTPProbeParserRejectsInvalidPort(t *testing.T) {
	var a types.HTTPGetAction
	if err := a.Unstring("http://localhost:99999/"); err == nil && a.Port == 0 {
		t.Errorf("Unstring accepted invalid HTTP port and silently converted it to zero")
	}
}
