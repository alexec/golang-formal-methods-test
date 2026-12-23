package types

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"sigs.k8s.io/yaml"
)

func parse(t *testing.T, s string) Task {
	t.Helper()
	var x Task
	if err := yaml.Unmarshal([]byte(s), &x); err != nil {
		t.Errorf("%s: %v", s, err)
	}
	return x
}

func TestPortOutOfRange(t *testing.T) {
	var x Task
	if err := yaml.Unmarshal([]byte("ports: 70000"), &x); err == nil {
		t.Errorf("accepted as %+v", x.Ports)
	}
}
func TestPortsNull(t *testing.T) {
	if x := parse(t, "ports:"); len(x.Ports) != 0 || x.GetType() != TaskTypeJob {
		t.Errorf("ports: null gives %+v, type %s", x.Ports, x.GetType())
	}
}
func TestPortsIntList(t *testing.T)  { parse(t, "ports: [8080]") }
func TestStringsNull(t *testing.T)   { parse(t, "args:") }
func TestStringsEmpty(t *testing.T)  { parse(t, `args: ""`) }
func TestEnvfileString(t *testing.T) { parse(t, "envfile: .env") }
func TestStringsMultiline(t *testing.T) {
	if x := parse(t, "args: |\n  a b\n  c d\n"); !reflect.DeepEqual([]string(x.Args), []string{"a", "b", "c", "d"}) {
		t.Errorf("%q", x.Args)
	}
}
func TestStringsDoubleSpace(t *testing.T) {
	if x := parse(t, `command: "echo  hi"`); len(x.Command) != 2 {
		t.Errorf("%q", x.Command)
	}
}
func TestProbeSubSecond(t *testing.T) {
	if x := parse(t, `readinessProbe: "tcp://localhost:80?period=500ms&initialDelay=100ms"`); x.ReadinessProbe.GetPeriod() > time.Second {
		t.Errorf("period=500ms gives %v, initialDelay=100ms gives %v", x.ReadinessProbe.GetPeriod(), x.ReadinessProbe.GetInitialDelay())
	}
}
func TestProbeQuery(t *testing.T) {
	if x := parse(t, `readinessProbe: "http://localhost:80/h?check=db"`); x.ReadinessProbe.HTTPGet.GetURL() != "http://localhost:80/h?check=db" {
		t.Error(x.ReadinessProbe.HTTPGet.GetURL())
	}
}
func TestProbePathNoSlash(t *testing.T) {
	if x := parse(t, `readinessProbe: {httpGet: {port: 8080, path: health}}`); x.ReadinessProbe.HTTPGet.GetURL() != "http://localhost:8080/health" {
		t.Error(x.ReadinessProbe.HTTPGet.GetURL())
	}
}
func TestEmptyProbeValidated(t *testing.T) {
	x := parse(t, `readinessProbe: {periodSeconds: 1}`)
	if x.Validate() == nil {
		t.Error("probe without an action passes Validate; probeLoop panics on it")
	}
}
func TestEnvfileAbsolute(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, ".env"), []byte("A=1\n"), 0644)
	if _, err := (Envfile{filepath.Join(d, ".env")}).Environ("sub"); err != nil {
		t.Error(err)
	}
}
func TestSkip(t *testing.T) {
	d := t.TempDir()
	now := time.Now()
	set := func(p string, age time.Duration) { os.Chtimes(filepath.Join(d, p), now.Add(-age), now.Add(-age)) }
	w := func(p string) {
		os.MkdirAll(filepath.Dir(filepath.Join(d, p)), 0755)
		os.WriteFile(filepath.Join(d, p), nil, 0644)
	}
	w("src/f")
	w("out/f")
	set("src/f", 2*time.Hour)
	set("src", 2*time.Hour)
	set("out/f", time.Hour)
	set("out", time.Hour)
	set(".", time.Hour)
	x := Task{WorkingDir: d, Watch: Strings{"src"}, Targets: Strings{"out"}}
	if !x.Skip() {
		t.Error("up to date, not skipped")
	}
	x.Watch = Strings{"."}
	if !x.Skip() {
		t.Error("watch . with target out: the target counts as its own source, so never skipped")
	}
	x.Watch = Strings{"src"}
	w("out/g")
	set("out/f", 3*time.Hour)
	set("out", time.Hour)
	set("out/g", time.Hour)
	t.Logf("target dir with one file older than source: skip=%v", x.Skip())
}
