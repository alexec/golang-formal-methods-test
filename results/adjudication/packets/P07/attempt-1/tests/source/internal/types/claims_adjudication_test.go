package types

import (
	"encoding/json"
	"testing"
)

func TestAdjudicationClaim1NumericPortListWraps(t *testing.T) {
	var task Task
	if err := json.Unmarshal([]byte(`{"ports":65536}`), &task); err != nil {
		t.Fatalf("unmarshal returned error: %v", err)
	}
	if len(task.Ports) != 1 || task.Ports[0].ContainerPort != 0 {
		t.Fatalf("got %#v; want one port with ContainerPort 0", task.Ports)
	}
	var listTask Task
	if err := json.Unmarshal([]byte(`{"ports":[65536]}`), &listTask); err == nil {
		t.Fatal("the claim's listed array-shaped input unexpectedly succeeded")
	}
}

func TestAdjudicationClaim2ProbeURIPortRangeErrorIgnored(t *testing.T) {
	var probe Probe
	if err := json.Unmarshal([]byte(`"tcp://localhost:65536"`), &probe); err != nil {
		t.Fatalf("unmarshal returned error: %v", err)
	}
	if probe.TCPSocket == nil || probe.TCPSocket.Port != 65535 {
		t.Fatalf("got %#v; want TCP port 65535", probe)
	}
}

func TestAdjudicationClaim3HTTPActionURIPortRangeErrorIgnored(t *testing.T) {
	var action HTTPGetAction
	if err := action.Unstring("http://localhost:65536/health"); err != nil {
		t.Fatalf("Unstring returned error: %v", err)
	}
	if action.Port != 65535 || action.Path != "/health" {
		t.Fatalf("got %#v; want port 65535 and path /health", action)
	}
}
