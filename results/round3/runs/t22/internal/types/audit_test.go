package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"sigs.k8s.io/yaml"
)

func task(t *testing.T, y string) (Task, error) {
	var x Task
	err := yaml.Unmarshal([]byte(y), &x)
	return x, err
}

func TestAuditPorts(t *testing.T) {
	if x, err := task(t, `ports: 70000`); err == nil {
		t.Errorf("ports: 70000 accepted as %d", x.Ports[0].ContainerPort)
	}
	if x, err := task(t, `ports: -1`); err == nil {
		t.Errorf("ports: -1 accepted as %d", x.Ports[0].ContainerPort)
	}
	if x, err := task(t, `ports:`); err != nil || len(x.Ports) != 0 {
		t.Errorf("empty ports: got %+v type=%s err=%v", []Port(x.Ports), x.GetType(), err)
	}
	if _, err := task(t, `ports: [8080]`); err != nil {
		t.Errorf("ports: [8080]: %v", err)
	}
}

func TestAuditStrings(t *testing.T) {
	for y, want := range map[string]Strings{
		`command: "echo  hi"`:  {"echo", "hi"},
		`command: "echo a\nb"`: {"echo", "a", "b"},
		`command:`:             nil,
		`command: ""`:          nil,
	} {
		x, err := task(t, y)
		if err != nil || !reflect.DeepEqual(x.Command, want) {
			t.Errorf("%s: got %q err=%v", y, []string(x.Command), err)
		}
	}
	in := Strings{"sh", "-c", "echo hi"}
	b, _ := json.Marshal(in)
	var out Strings
	json.Unmarshal(b, &out)
	if !reflect.DeepEqual(in, out) {
		t.Errorf("round trip %q -> %s -> %q", []string(in), b, []string(out))
	}
}

func TestAuditEnvfileString(t *testing.T) {
	if _, err := task(t, `envfile: .env`); err != nil {
		t.Errorf("envfile: .env: %v", err)
	}
}

func TestAuditWorkingDir(t *testing.T) {
	t.Chdir(t.TempDir())
	os.WriteFile(".env", []byte("A=1\n"), 0o644)
	os.Mkdir("sub", 0o755)
	abs, _ := filepath.Abs(".env")
	x := Task{WorkingDir: "sub", Envfile: Envfile{abs}}
	if _, err := x.Environ(); err != nil {
		t.Errorf("absolute envfile with workingDir: %v", err)
	}
	y := Task{Image: "img", WorkingDir: "/app", Envfile: Envfile{".env"}}
	if _, err := y.Environ(); err != nil {
		t.Errorf("container workingDir applied to host envfile: %v", err)
	}
}

func TestAuditProbeParse(t *testing.T) {
	var p Probe
	if err := p.Unstring("http://localhost:80/?period=500ms"); err == nil && p.GetPeriod().Milliseconds() != 500 {
		t.Errorf("period=500ms silently became %v", p.GetPeriod())
	}
	p = Probe{}
	if err := p.Unstring("tcp://localhost:80?failureThreshold=abc&period=10"); err == nil {
		t.Errorf("garbage accepted: threshold=%d period=%v", p.GetFailureThreshold(), p.GetPeriod())
	}
	p = Probe{}
	if err := p.Unstring("tcp://localhost:99999"); err == nil {
		t.Errorf("port 99999 accepted as %d", p.TCPSocket.Port)
	}
	if u := (HTTPGetAction{Port: 8080, Path: "healthz"}).GetURL(); u != "http://localhost:8080/healthz" {
		t.Errorf("GetURL=%s", u)
	}
}

func TestAuditTypeCase(t *testing.T) {
	x, err := task(t, `{type: service, sh: x}`)
	if err == nil && x.Validate() == nil && x.GetRestartPolicy() != "Always" {
		t.Errorf("type: service accepted, but policy=%s and GetType()==Service is %v", x.GetRestartPolicy(), x.GetType() == TaskTypeService)
	}
}

func TestAuditDuplicateLegacyNames(t *testing.T) {
	var w Workflow
	if err := yaml.Unmarshal([]byte(`tasks: [{name: a, sh: one}, {name: a, sh: two}]`), &w); err == nil {
		t.Errorf("duplicate names accepted, %d task(s) kept: %s", len(w.Tasks), w.Tasks["a"].Sh)
	}
}
