package types

import (
	"encoding/json"
	"testing"
)

func TestAuditPortRejectsInvalidContainerWhenHostIsValid(t *testing.T) {
	var p Port
	if err := p.Unstring("not-a-port:80"); err == nil {
		t.Fatalf("Unstring accepted invalid container component: %#v", p)
	}
}

func TestAuditPortsRejectsOutOfRangeNumericPort(t *testing.T) {
	var p Ports
	if err := json.Unmarshal([]byte("70000"), &p); err == nil {
		t.Fatalf("Ports accepted out-of-range numeric port: %#v", p)
	}
}

func TestAuditHTTPPortRejectsOutOfRangePort(t *testing.T) {
	var a HTTPGetAction
	if err := a.Unstring("http://localhost:70000"); err == nil {
		t.Fatalf("HTTPGetAction accepted out-of-range port: %#v", a)
	}
}

