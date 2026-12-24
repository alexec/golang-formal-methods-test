package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sigs.k8s.io/yaml"
)

func TestAuditPortsInteger(t *testing.T) {
	var a, b Ports
	if err := json.Unmarshal([]byte(`8080`), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`"8080"`), &b); err != nil {
		t.Fatal(err)
	}
	if a[0] != b[0] {
		t.Errorf("ports: 8080 => %+v; ports: \"8080\" => %+v", a[0], b[0])
	}
}

func TestAuditPortsOutOfRange(t *testing.T) {
	for _, in := range []string{`70000`, `-1`} {
		var a Ports
		if err := json.Unmarshal([]byte(in), &a); err == nil {
			t.Errorf("ports: %s accepted as %+v", in, a[0])
		}
	}
}

func TestAuditPortsIntegerList(t *testing.T) {
	var w Workflow
	if err := yaml.Unmarshal([]byte("tasks: {a: {ports: [8080]}}"), &w); err != nil {
		t.Errorf("ports: [8080]: %v", err)
	}
}

func TestAuditEnvfileString(t *testing.T) {
	var w Workflow
	if err := yaml.Unmarshal([]byte("tasks: {a: {command: env, envfile: .env}}"), &w); err != nil {
		t.Errorf("envfile: .env: %v", err)
	}
}

func TestAuditProbeSubSecond(t *testing.T) {
	var p Probe
	if err := p.Unstring("tcp://localhost:80?period=500ms&initialDelay=abc"); err != nil {
		return
	}
	t.Errorf("period=500ms gives %v, initialDelay=abc gives no error, %v", p.GetPeriod(), p.GetInitialDelay())
}

func TestAuditStringsMultiline(t *testing.T) {
	var s Strings
	if err := json.Unmarshal([]byte(`"echo a\nb c"`), &s); err == nil && len(s) != 4 {
		t.Errorf("rest of the string dropped: %q", s)
	}
}

func TestAuditSkipDirectory(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "src")
	_ = os.Mkdir(src, 0755)
	f, out := filepath.Join(src, "a.go"), filepath.Join(d, "out")
	_ = os.WriteFile(f, nil, 0644)
	_ = os.WriteFile(out, nil, 0644)
	now := time.Now()
	_ = os.Chtimes(src, now.Add(-time.Hour), now.Add(-time.Hour))
	_ = os.Chtimes(out, now.Add(-time.Minute), now.Add(-time.Minute))
	_ = os.Chtimes(f, now.Add(-time.Second), now.Add(-time.Second)) // edited after the build
	task := Task{WorkingDir: d, Watch: Strings{"src"}, Targets: Strings{"out"}}
	if task.Skip() {
		t.Error("Skip()=true although src/a.go is newer than out")
	}
}
