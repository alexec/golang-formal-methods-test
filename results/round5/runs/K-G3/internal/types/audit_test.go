package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestAuditEnvfileString(t *testing.T) {
	var s Spec
	if err := json.Unmarshal([]byte(`{"envfile": ".env"}`), &s); err != nil {
		t.Errorf("envfile as a string: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"tasks":{"a":{"watch":"src"}}}`), &s); err != nil {
		t.Errorf("control: %v", err)
	}
}

func TestAuditPortsRange(t *testing.T) {
	for _, in := range []string{`99999`, `-1`, `"99999"`} {
		var p Ports
		err := json.Unmarshal([]byte(in), &p)
		if err == nil {
			t.Errorf("ports %s accepted as %d", in, p[0].ContainerPort)
		}
	}
}

func TestAuditPortsNumberList(t *testing.T) {
	var p Ports
	if err := json.Unmarshal([]byte(`[8080]`), &p); err != nil {
		t.Errorf("ports [8080]: %v (8080 and \"8080\" are accepted)", err)
	}
}

func TestAuditProbeString(t *testing.T) {
	for in, want := range map[string]Probe{
		"http://localhost:80/h?period=500ms":           {PeriodSeconds: 1},
		"http://localhost:80/h?failureThreshold=three": {},
		"tcp://localhost:80?initialDelay=5":            {},
	} {
		var p Probe
		err := p.Unstring(in)
		t.Logf("%s -> err=%v period=%v delay=%v failures=%d (want error or %+v)", in, err, p.GetPeriod(), p.GetInitialDelay(), p.GetFailureThreshold(), want)
		if err == nil {
			t.Errorf("%s silently accepted with defaults", in)
		}
	}
}

func TestAuditLowercaseType(t *testing.T) {
	// the doc comment on Task.Type says "service" or "job"
	var k Task
	json.Unmarshal([]byte(`{"type":"service","sh":"x"}`), &k)
	if err := k.Validate(); err == nil && (k.GetType() != TaskTypeService || k.GetRestartPolicy() != "Always") {
		t.Errorf("type: service accepted, but GetType=%q RestartPolicy=%q", k.GetType(), k.GetRestartPolicy())
	}
}

func TestAuditSkipWatchedDir(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "src"), 0755)
	old := time.Now().Add(-time.Hour)
	f := filepath.Join(d, "src/main.go")
	os.WriteFile(f, []byte("1"), 0644)
	os.Chtimes(f, old, old)
	os.Chtimes(filepath.Join(d, "src"), old, old)
	bin := filepath.Join(d, "bin")
	os.WriteFile(bin, nil, 0644)
	os.Chtimes(bin, old.Add(time.Minute), old.Add(time.Minute))
	os.WriteFile(f, []byte("2"), 0644) // edit: newer than bin
	k := Task{WorkingDir: d, Watch: Strings{"src"}, Targets: Strings{"bin"}}
	if k.Skip() {
		t.Error("src/main.go is newer than bin, but the task is skipped")
	}
}

func FuzzPortsRoundTrip(f *testing.F) {
	f.Add(`8080`)
	f.Add(`"8080:9090"`)
	f.Add(`[{"containerPort":1,"hostPort":2}]`)
	f.Fuzz(func(t *testing.T, s string) {
		var a, b Ports
		if !json.Valid([]byte(s)) || json.Unmarshal([]byte(s), &a) != nil {
			return
		}
		if len(a) == 0 {
			return // omitempty drops it
		}
		d, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(d, &b); err != nil {
			t.Fatalf("%s -> %s: %v", s, d, err)
		}
		if !reflect.DeepEqual(a.Map(), b.Map()) {
			t.Fatalf("%s -> %s", s, d)
		}
	})
}

func FuzzProbeRoundTrip(f *testing.F) {
	f.Add(`{"httpGet":{"port":80,"path":"/h"},"periodSeconds":3}`)
	f.Add(`"tcp://localhost:80?period=3s&failureThreshold=2"`)
	f.Add(`{"httpGet":{"path":"/h"}}`)
	f.Fuzz(func(t *testing.T, s string) {
		var a, b Probe
		if !json.Valid([]byte(s)) || json.Unmarshal([]byte(s), &a) != nil {
			return
		}
		if a.HTTPGet != nil && a.HTTPGet.Path != "" && a.HTTPGet.Path[0] != 0x2f {
			return // known: path is glued to the port
		}
		if a.HTTPGet == nil && a.TCPSocket == nil {
			return // known: see TestAuditEmptyProbePanics
		}
		d, _ := json.Marshal(a)
		if err := json.Unmarshal(d, &b); err != nil {
			t.Fatalf("%s -> %s: %v", s, d, err)
		}
		if a.HTTPGet != nil && b.HTTPGet != nil && a.HTTPGet.GetURL() != b.HTTPGet.GetURL() {
			t.Fatalf("%s -> %s: %s != %s", s, d, a.HTTPGet.GetURL(), b.HTTPGet.GetURL())
		}
		if a.GetInitialDelay() != b.GetInitialDelay() || a.GetPeriod() != b.GetPeriod() {
			t.Fatalf("%s -> %s: timing differs", s, d)
		}
	})
}

func FuzzStrings(f *testing.F) {
	f.Add(`"echo hi"`)
	f.Fuzz(func(t *testing.T, s string) {
		var x string
		var a Strings
		if json.Unmarshal([]byte(s), &x) != nil || s[0] != '"' || json.Unmarshal([]byte(s), &a) != nil {
			return
		}
		for _, w := range a {
			if w == "" {
				t.Fatalf("%s -> %q: empty word", s, a)
			}
		}
	})
}

func TestAuditPortsNull(t *testing.T) {
	var k Task
	if err := json.Unmarshal([]byte(`{"sh":"true","ports":null}`), &k); err != nil {
		t.Fatal(err)
	}
	if len(k.Ports) != 0 {
		t.Errorf("ports: null -> %+v, type=%s, restart=%s, probe=%s", k.Ports, k.GetType(), k.GetRestartPolicy(), k.GetReadinessProbe())
	}
}

func TestAuditStringsWhitespace(t *testing.T) {
	for in, want := range map[string]Strings{`"echo  hi"`: {"echo", "hi"}, `"echo a\necho b"`: nil, `null`: nil} {
		var s Strings
		err := json.Unmarshal([]byte(in), &s)
		t.Logf("%s -> %q %v", in, s, err)
		if in != `"echo a\necho b"` && (err != nil || !reflect.DeepEqual(s, want)) {
			t.Errorf("%s -> %q, %v; want %q", in, s, err, want)
		}
		if in == `"echo a\necho b"` && err == nil && len(s) == 2 {
			t.Errorf("%s -> %q: second line silently dropped", in, s)
		}
	}
}
