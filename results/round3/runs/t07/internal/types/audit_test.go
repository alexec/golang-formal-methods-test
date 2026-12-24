package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestAuditLegacyTaskNames(t *testing.T) {
	var w Workflow
	if err := json.Unmarshal([]byte(`{"spec":{"tasks":[{"name":"a","sh":"true"},{"name":"b","sh":"false"}]}}`), &w); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.Tasks["a"]; !ok || len(w.Tasks) != 2 {
		t.Fatalf("want tasks a,b; got %#v", w.Tasks)
	}
}
func TestAuditEnvfileString(t *testing.T) {
	var x Task
	if err := json.Unmarshal([]byte(`{"envfile":".env"}`), &x); err != nil {
		t.Fatal(err)
	}
}
func TestAuditPortsOverflow(t *testing.T) {
	var p Ports
	err := json.Unmarshal([]byte(`70000`), &p)
	if err == nil {
		t.Fatalf("70000 accepted as %+v", p)
	}
}
func TestAuditPortsNull(t *testing.T) {
	var x Task
	if err := json.Unmarshal([]byte(`{"sh":"true","ports":null}`), &x); err != nil {
		t.Fatal(err)
	}
	if len(x.Ports) != 0 || x.GetType() != TaskTypeJob {
		t.Fatalf("ports=%+v type=%s", x.Ports, x.GetType())
	}
}
func TestAuditStringsNull(t *testing.T) {
	var x Task
	if err := json.Unmarshal([]byte(`{"sh":"true","dependencies":null}`), &x); err != nil {
		t.Fatal(err)
	}
}
func TestAuditProbeSubSecond(t *testing.T) {
	var p Probe
	if err := p.Unstring("tcp://localhost:80?period=500ms"); err != nil {
		t.Fatal(err)
	}
	if p.GetPeriod() > time.Second {
		t.Fatalf("period=%v", p.GetPeriod())
	}
}
func TestAuditProbeBadPort(t *testing.T) {
	var p Probe
	if err := p.Unstring("tcp://localhost:99999"); err == nil {
		t.Fatalf("accepted, port=%d", p.TCPSocket.Port)
	}
}
func TestAuditProbeQuery(t *testing.T) {
	var p Probe
	if err := p.Unstring("http://localhost:80/h?check=db"); err != nil {
		t.Fatal(err)
	}
	if g := p.HTTPGet.GetURL(); g != "http://localhost:80/h?check=db" {
		t.Fatal(g)
	}
}
func TestAuditAbsoluteEnvfile(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, "x.env")
	os.WriteFile(f, []byte("A=1\n"), 0600)
	x := Task{WorkingDir: d, Envfile: Envfile{f}}
	if _, err := x.Environ(); err != nil {
		t.Fatal(err)
	}
}
func TestAuditSkipNestedSource(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "src"), 0755)
	src := filepath.Join(d, "src", "main.go")
	out := filepath.Join(d, "out")
	os.WriteFile(src, []byte("1"), 0600)
	os.WriteFile(out, []byte("1"), 0600)
	now := time.Now()
	os.Chtimes(filepath.Join(d, "src"), now.Add(-time.Hour), now.Add(-time.Hour))
	os.Chtimes(out, now.Add(-time.Minute), now.Add(-time.Minute))
	os.WriteFile(src, []byte("2"), 0600) // edit in place, newer than the target
	x := Task{WorkingDir: d, Watch: Strings{"src"}, Targets: Strings{"out"}}
	if x.Skip() {
		t.Fatal("Skip()=true although src/main.go is newer than out")
	}
}
func TestAuditPortsMarshalRace(t *testing.T) {
	x := Task{Ports: Ports{{ContainerPort: 9000, HostPort: 9000}, {ContainerPort: 8000, HostPort: 8000}}}
	before := x.GetReadinessProbe().TCPSocket.Port
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { json.Marshal(x) })
	}
	wg.Wait()
	if after := x.GetReadinessProbe().TCPSocket.Port; after != before {
		t.Fatalf("marshalling changed the default readiness port %d -> %d", before, after)
	}
}
