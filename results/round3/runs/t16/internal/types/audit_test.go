package types

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"sigs.k8s.io/yaml"
)

func task(t *testing.T, y string) (Task, error) {
	var x Task
	err := yaml.Unmarshal([]byte(y), &x)
	return x, err
}

func TestA_EnvfileString(t *testing.T) {
	if _, err := task(t, `envfile: .env`); err != nil {
		t.Error(err)
	}
}
func TestA_PortIntOverflow(t *testing.T) {
	if x, err := task(t, `ports: 70000`); err == nil {
		t.Errorf("ports: 70000 accepted as %v", x.Ports)
	}
	if x, err := task(t, `ports: -1`); err == nil {
		t.Errorf("ports: -1 accepted as %v", x.Ports)
	}
	if _, err := task(t, `ports: "70000"`); err == nil {
		t.Error("string 70000 accepted")
	}
}
func TestA_PortIntList(t *testing.T) {
	if _, err := task(t, `ports: [8080]`); err != nil {
		t.Error(err)
	}
}
func TestA_StringsMultiline(t *testing.T) {
	x, err := task(t, "dependencies: |\n  a\n  b\n")
	if err == nil && !reflect.DeepEqual([]string(x.Dependencies), []string{"a", "b"}) {
		t.Errorf("second line silently dropped: %q", x.Dependencies)
	}
}
func TestA_StringsDoubleSpace(t *testing.T) {
	x, err := task(t, `command: "echo  hi"`)
	if err != nil || len(x.Command) != 2 {
		t.Errorf("%q %v", x.Command, err)
	}
}
func TestA_StringsEmpty(t *testing.T) {
	if _, err := task(t, `args: ""`); err != nil {
		t.Error(err)
	}
}
func TestA_Probe(t *testing.T) {
	x, err := task(t, `readinessProbe: "http://localhost:80/h?period=500ms&initialDelay=500ms"`)
	if err != nil {
		t.Fatal(err)
	}
	if p := x.ReadinessProbe; p.GetPeriod() > time.Second || p.GetInitialDelay() > time.Second {
		t.Errorf("500ms became period=%v initialDelay=%v", p.GetPeriod(), p.GetInitialDelay())
	}
	for _, s := range []string{"tcp://localhost:80?period=abc", "tcp://localhost:80?failureThreshold=x"} {
		if err := new(Probe).Unstring(s); err == nil {
			t.Errorf("%s accepted", s)
		}
	}
}
func TestA_SkipDir(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "src"), 0755)
	os.WriteFile(filepath.Join(d, "src/a"), nil, 0644)
	os.WriteFile(filepath.Join(d, "out"), nil, 0644)
	now := time.Now()
	os.Chtimes(filepath.Join(d, "src"), now, now.Add(-3*time.Hour))
	os.Chtimes(filepath.Join(d, "out"), now, now.Add(-2*time.Hour))
	os.Chtimes(filepath.Join(d, "src/a"), now, now.Add(-1*time.Hour))
	x := Task{WorkingDir: d, Watch: Strings{"src"}, Targets: Strings{"out"}}
	if x.Skip() {
		t.Error("Skip()=true, but src/a is newer than out")
	}
}
func TestA_AbsoluteEnvfile(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, ".env")
	os.WriteFile(f, []byte("A=1\n"), 0644)
	x := Task{WorkingDir: d, Envfile: Envfile{f}}
	if _, err := x.Environ(); err != nil {
		t.Error(err)
	}
}
func TestA_LowercaseType(t *testing.T) {
	x, _ := task(t, `type: service`)
	if err := x.Validate(); err == nil && x.GetType() != TaskTypeService {
		t.Errorf("type: service accepted but GetType=%q restartPolicy=%q", x.GetType(), x.GetRestartPolicy())
	}
}
func TestA_RoundTrips(t *testing.T) {
	for _, s := range []string{"80", "80:8080"} {
		var p Port
		if err := p.Unstring(s); err != nil || p.String() != s {
			t.Errorf("%s -> %v %v", s, p, err)
		}
	}
	for _, s := range []string{"A=1", "A=b=c", "A="} {
		var v EnvVar
		v.Unstring(s)
		if g, _ := v.String(); g != s {
			t.Errorf("%s -> %s", s, g)
		}
	}
}
func TestA_EnvPrecedence(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "e"), []byte("A=specfile\n"), 0644)
	e, err := Environ(Spec{Envfile: Envfile{filepath.Join(d, "e")}, Env: EnvVars{"A": "spec"}}, Task{Env: EnvVars{"A": "task"}})
	if err != nil || !reflect.DeepEqual(e, []string{"A=specfile", "A=spec", "A=task"}) {
		t.Errorf("%v %v", e, err)
	}
}
