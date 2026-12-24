package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPortsIntRange(t *testing.T) {
	for _, s := range []string{"70000", "-1"} {
		var p Ports
		if err := json.Unmarshal([]byte(s), &p); err == nil {
			t.Errorf("ports: %s accepted as %d", s, p[0].ContainerPort)
		}
	}
}

func TestPortsIntList(t *testing.T) {
	var p Ports
	if err := json.Unmarshal([]byte("[8080]"), &p); err != nil {
		t.Error(err)
	}
}

func TestEnvfileString(t *testing.T) {
	var s Spec
	if err := json.Unmarshal([]byte(`{"envfile": ".env"}`), &s); err != nil {
		t.Error(err)
	}
}

func TestEnvfileAbsolutePath(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, ".env")
	os.WriteFile(f, []byte("A=1\n"), 0644)
	if _, err := (&Task{WorkingDir: "app", Envfile: Envfile{f}}).Environ(); err != nil {
		t.Error(err)
	}
}

func TestStringsInputs(t *testing.T) {
	for in, want := range map[string]int{`"a b\nc d"`: 4, `"a  b"`: 2, `""`: 0, `null`: 0} {
		var s Strings
		err := json.Unmarshal([]byte(in), &s)
		if err != nil || len(s) != want {
			t.Errorf("%s: got %q err=%v, want %d items", in, s, err, want)
		}
	}
}

func TestProbeURL(t *testing.T) {
	var p Probe
	if err := p.Unstring("http://localhost:80/?period=500ms"); err != nil || p.GetPeriod() > time.Second {
		t.Errorf("period=500ms: got %v err=%v", p.GetPeriod(), err)
	}
	for _, s := range []string{"http://localhost:80/?period=abc", "http://localhost:80/?failureThreshold=x", "http://localhost:99999/", "http://example.com:80/", "localhost:8080"} {
		p = Probe{}
		if err := p.Unstring(s); err == nil {
			t.Errorf("%s accepted silently: tcp=%+v http=%+v period=%v fail=%d", s, p.TCPSocket, p.HTTPGet, p.GetPeriod(), p.GetFailureThreshold())
		}
	}
	p = Probe{}
	p.Unstring("http://localhost:80/health?full=1")
	if got := p.HTTPGet.GetURL(); got != "http://localhost:80/health?full=1" {
		t.Errorf("request query dropped: %s", got)
	}
}
