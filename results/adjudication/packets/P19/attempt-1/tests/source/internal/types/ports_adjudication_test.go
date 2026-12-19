package types

import (
	"encoding/json"
	"testing"
)

func TestAdjudicationInvalidContainerPartIsAccepted(t *testing.T) {
	for _, input := range []struct {
		input         string
		containerPort uint16
	}{
		{"bad:123", 0},
		{":8080", 0},
		{"70000:80", 65535},
	} {
		var port Port
		if err := port.Unstring(input.input); err != nil {
			t.Fatalf("Unstring(%q) returned error: %v", input.input, err)
		}
		if port.ContainerPort != input.containerPort {
			t.Fatalf("Unstring(%q) produced %#v, want container port %d", input.input, port, input.containerPort)
		}
	}
}

func TestAdjudicationScalarPortOverflowIsAccepted(t *testing.T) {
	var ports Ports
	if err := json.Unmarshal([]byte("65536"), &ports); err != nil {
		t.Fatalf("unmarshal returned error: %v", err)
	}
	if len(ports) != 1 || ports[0].ContainerPort != 0 {
		t.Fatalf("unmarshal produced %#v, want one wrapped port 0", ports)
	}
}

func TestAdjudicationNumberArrayRejectedWhileScalarAccepted(t *testing.T) {
	var scalar Ports
	if err := json.Unmarshal([]byte("8080"), &scalar); err != nil {
		t.Fatalf("scalar numeric port rejected: %v", err)
	}
	var array Ports
	if err := json.Unmarshal([]byte("[8080]"), &array); err == nil {
		t.Fatal("numeric port array was unexpectedly accepted")
	}
}
