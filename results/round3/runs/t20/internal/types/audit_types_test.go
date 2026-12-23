package types

import (
	"testing"

	"sigs.k8s.io/yaml"
)

func task(t *testing.T, s string) (Task, error) {
	var x Task
	err := yaml.Unmarshal([]byte(s), &x)
	t.Logf("%q -> ports=%#v command=%q args=%q envfile=%q probe=%v type=%s err=%v", s, x.Ports, x.Command, x.Args, x.Envfile, x.LivenessProbe, x.GetType(), err)
	return x, err
}

func TestAuditPortOverflow(t *testing.T) {
	for _, s := range []string{"ports: 70000", "ports: -1"} {
		if x, err := task(t, s); err == nil {
			t.Errorf("accepted as %d", x.Ports[0].ContainerPort)
		}
	}
	if _, err := task(t, `ports: "70000"`); err == nil {
		t.Error("string accepted")
	}
}
func TestAuditPortsIntList(t *testing.T) {
	if _, err := task(t, "ports: [8080]"); err != nil {
		t.Error(err)
	}
}
func TestAuditNullPorts(t *testing.T) {
	if x, err := task(t, "ports:"); err != nil || len(x.Ports) != 0 {
		t.Errorf("null ports: %v %v", x.Ports, err)
	}
}
func TestAuditNullStrings(t *testing.T) {
	if _, err := task(t, "dependencies:"); err != nil {
		t.Error(err)
	}
}
func TestAuditMultilineCommand(t *testing.T) {
	x, err := task(t, "command: |\n  echo a\n  echo b\n")
	if err == nil && len(x.Command) < 4 {
		t.Errorf("rest dropped silently: %q", x.Command)
	}
}
func TestAuditEnvfileString(t *testing.T) {
	if _, err := task(t, "envfile: .env"); err != nil {
		t.Error(err)
	}
}
func TestAuditProbeURL(t *testing.T) {
	x, err := task(t, `livenessProbe: "http://localhost:80/?period=500ms&initialDelay=1500ms&failureThreshold=abc"`)
	if err == nil {
		t.Errorf("accepted with period=%v initialDelay=%v failureThreshold=%v", x.LivenessProbe.GetPeriod(), x.LivenessProbe.GetInitialDelay(), x.LivenessProbe.GetFailureThreshold())
	}
}

func TestAuditProbeURLQueryAndPath(t *testing.T) {
	x, _ := task(t, `livenessProbe: "http://localhost:80/h?full=1"`)
	if u := x.LivenessProbe.HTTPGet.GetURL(); u != "http://localhost:80/h?full=1" {
		t.Errorf("probes %q", u)
	}
	x, _ = task(t, `livenessProbe: {httpGet: {port: 80, path: healthz}}`)
	if u := x.LivenessProbe.HTTPGet.GetURL(); u != "http://localhost:80/healthz" {
		t.Errorf("probes %q", u)
	}
}
