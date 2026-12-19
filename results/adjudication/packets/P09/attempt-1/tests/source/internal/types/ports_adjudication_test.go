package types

import (
	"encoding/json"
	"testing"
)

func TestAdjudicationClaim1InvalidContainerPortIsAccepted(t *testing.T) {
	for _, tc := range []struct {
		input           string
		container, host uint16
	}{
		{"bad:80", 0, 80},
		{":8080", 0, 8080},
		{"70000:80", 65535, 80},
	} {
		var port Port
		if err := port.Unstring(tc.input); err != nil {
			t.Fatalf("Unstring(%q) returned error: %v", tc.input, err)
		}
		if port.ContainerPort != tc.container || port.HostPort != tc.host {
			t.Fatalf("Unstring(%q) got container=%d host=%d, want %d and %d", tc.input, port.ContainerPort, port.HostPort, tc.container, tc.host)
		}
	}
}

func TestAdjudicationClaim2UncheckedScalarAndArrayBehavior(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  uint16
	}{
		{"65536", 0},
		{"-1", 65535},
	} {
		var ports Ports
		if err := json.Unmarshal([]byte(tc.input), &ports); err != nil {
			t.Fatalf("scalar %s returned error: %v", tc.input, err)
		}
		if len(ports) != 1 || ports[0].ContainerPort != tc.want {
			t.Fatalf("scalar %s produced %#v, want port %d", tc.input, ports, tc.want)
		}

		var task Task
		if err := json.Unmarshal([]byte(`{"ports":`+tc.input+`}`), &task); err != nil {
			t.Fatalf("task with scalar port %s returned error: %v", tc.input, err)
		}
		if len(task.Ports) != 1 || task.Ports[0].ContainerPort != tc.want {
			t.Fatalf("task with scalar port %s produced %#v, want port %d", tc.input, task.Ports, tc.want)
		}
	}

	for _, input := range []string{"[65536]", "[-1]"} {
		var ports Ports
		if err := json.Unmarshal([]byte(input), &ports); err == nil {
			t.Fatalf("array %s was unexpectedly accepted: %#v", input, ports)
		}
	}
}

func TestAdjudicationClaim3InvalidProbePortsAreAccepted(t *testing.T) {
	var action HTTPGetAction
	if err := action.Unstring("http://localhost:99999/"); err != nil {
		t.Fatalf("HTTP action returned error: %v", err)
	}
	if action.Port != 65535 {
		t.Fatalf("HTTP action port=%d, want saturated 65535", action.Port)
	}

	var probe Probe
	if err := probe.Unstring("tcp://localhost:99999"); err != nil {
		t.Fatalf("probe returned error: %v", err)
	}
	if probe.TCPSocket == nil || probe.TCPSocket.Port != 65535 {
		t.Fatalf("probe socket=%#v, want port 65535", probe.TCPSocket)
	}
}
