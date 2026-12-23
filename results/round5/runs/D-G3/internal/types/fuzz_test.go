package types

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// Oracle: any workflow that parses must survive marshal -> unmarshal.
func FuzzWorkflowRoundTrip(f *testing.F) {
	f.Add([]byte(`{"tasks":{"a":{"command":"echo hi","ports":"80:8080 90","env":{"A":"1"},"readinessProbe":"http://localhost:80/x?period=3s&successThreshold=2"}}}`))
	f.Add([]byte(`{"spec":{"tasks":[{"name":"a","command":["x","y"],"env":["A=b=c"],"ports":[{"containerPort":1}],"livenessProbe":{"tcpSocket":{"port":3}}}]}}`))
	f.Add([]byte(`{"tasks":{"a":{"ports":80,"watch":"a b","dependencies":["b"],"lifecycle":{"onSuccess":"b"}},"b":{}},"semaphores":{"x":1},"env":{"Q":"z"}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var w Workflow
		if json.Unmarshal(data, &w) != nil {
			return
		}
		out, err := json.Marshal(w)
		if err != nil {
			t.Fatalf("parsed but does not marshal: %v", err)
		}
		var w2 Workflow
		if err := json.Unmarshal(out, &w2); err != nil {
			t.Fatalf("own output does not parse: %v\n%s", err, out)
		}
		for n, a := range w.Tasks {
			b := w2.Tasks[n]
			if a.GetType() != b.GetType() || !reflect.DeepEqual(a.GetHostPorts(), b.GetHostPorts()) || !reflect.DeepEqual([]string(a.GetCommand()), []string(b.GetCommand())) {
				t.Fatalf("task %q changed: %+v -> %+v", n, a, b)
			}
		}
	})
}

// Oracle: every port in the input number is preserved or rejected.
func FuzzPortsNumber(f *testing.F) {
	f.Add(int64(80))
	f.Fuzz(func(t *testing.T, n int64) {
		var p Ports
		if json.Unmarshal([]byte(fmt.Sprint(n)), &p) != nil {
			return
		}
		if len(p) != 1 || int64(p[0].ContainerPort) != n {
			t.Fatalf("ports: %d accepted as %+v", n, p)
		}
	})
}

// Oracle: a command string that parses must keep all non-space characters
// (quotes aside).
func FuzzStringsKeepsInput(f *testing.F) {
	f.Add("echo hello world")
	f.Add("sh -c \"echo a b\"")
	f.Fuzz(func(t *testing.T, s string) {
		if strings.ContainsAny(s, "\"\r\ufffd") {
			return
		}
		q, _ := json.Marshal(s)
		var want string
		if json.Unmarshal(q, &want); want != s {
			return
		}
		var p Strings
		if json.Unmarshal(q, &p) != nil {
			return
		}
		strip := func(s string) string { return strings.NewReplacer(" ", "", "\n", "").Replace(s) }
		if strip(strings.Join(p, "")) != strip(s) {
			t.Fatalf("%q parsed as %q: input lost", s, []string(p))
		}
	})
}

// Oracle: the empty / null value of an optional list means "not set".
func TestRapidNullIsUnset(t *testing.T) {
	for _, field := range []string{"ports", "command", "args", "watch", "dependencies", "targets", "manifests", "env", "envfile", "volumeMounts"} {
		t.Run(field, func(t *testing.T) {
			rapid.Check(t, func(t *rapid.T) {
				v := rapid.SampledFrom([]string{"null", "[]"}).Draw(t, "value")
				var a Task
				if err := json.Unmarshal([]byte(fmt.Sprintf(`{%q:%s}`, field, v)), &a); err != nil {
					t.Fatalf("%s: %s rejected: %v", field, v, err)
				}
				if a.GetType() != TaskTypeJob || len(a.Ports) != 0 {
					t.Fatalf("%s: %s gives type %s ports %+v", field, v, a.GetType(), a.Ports)
				}
			})
		})
	}
}

func FuzzEnvVar(f *testing.F) {
	f.Add("A=b=c")
	f.Fuzz(func(t *testing.T, s string) {
		var v EnvVar
		if v.Unstring(s) != nil {
			return
		}
		if o, _ := v.String(); o != s || strings.Contains(v.Name, "=") {
			t.Fatalf("%q -> %+v", s, v)
		}
	})
}

func genProbe(t *rapid.T) Probe {
	p := Probe{
		InitialDelaySeconds: rapid.Int32Range(0, 100000).Draw(t, "delay"),
		PeriodSeconds:       rapid.Int32Range(0, 100000).Draw(t, "period"),
		SuccessThreshold:    rapid.Int32Range(0, 1000).Draw(t, "succ"),
		FailureThreshold:    rapid.Int32Range(0, 1000).Draw(t, "fail"),
	}
	port := rapid.Uint16Range(1, 65535).Draw(t, "port")
	if rapid.Bool().Draw(t, "tcp") {
		p.TCPSocket = &TCPSocketAction{Port: port}
	} else {
		p.HTTPGet = &HTTPGetAction{Port: port, Scheme: rapid.SampledFrom([]string{"http", "https"}).Draw(t, "scheme"),
			Path: rapid.StringMatching(`(/[a-z0-9 %?#=&]{0,6}){0,3}`).Draw(t, "path")}
	}
	return p
}

func TestRapidProbeRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := genProbe(t)
		data, _ := json.Marshal(p)
		var q Probe
		if err := json.Unmarshal(data, &q); err != nil {
			t.Fatalf("%s: %v", data, err)
		}
		if !reflect.DeepEqual(p, q) {
			t.Fatalf("%s: %+v != %+v", data, p, q)
		}
	})
}

// Oracle: the request made for a probe URL has the path and query of that URL,
// and the timing options that were written.
func TestRapidProbeURLRespected(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		path := "/" + rapid.StringMatching(`[a-z]{0,3}(%20[a-z])?`).Draw(t, "path")
		query := rapid.SampledFrom([]string{"", "?full=1", "?x=y&period=1s"}).Draw(t, "query")
		s := "http://localhost:81" + path + query
		var p Probe
		if err := p.Unstring(s); err != nil {
			t.Skip()
		}
		want := strings.ReplaceAll(strings.ReplaceAll(s, "&period=1s", ""), "?period=1s", "")
		if got := p.HTTPGet.GetURL(); got != want {
			t.Fatalf("probe %q requests %q", s, got)
		}
	})
}

func TestRapidProbeDurations(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ms := rapid.IntRange(1, 10000).Draw(t, "ms")
		d := time.Duration(ms) * time.Millisecond
		var p Probe
		if err := p.Unstring("tcp://localhost:80?period=" + d.String()); err != nil {
			t.Fatal(err)
		}
		if diff := p.GetPeriod() - d; diff > time.Second || diff < -time.Second {
			t.Fatalf("period=%s gives %s", d, p.GetPeriod())
		}
	})
}

// Model: skip iff all targets exist and are newer than every watched file,
// where a watched directory means the files in it (run.go watches it recursively).
func TestRapidSkipModel(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dir, err := os.MkdirTemp("", "skip")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		base := time.Now().Add(-time.Hour)
		touch := func(name string, sec int) {
			p := filepath.Join(dir, name)
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			_ = os.Chtimes(p, base.Add(time.Duration(sec)*time.Second), base.Add(time.Duration(sec)*time.Second))
		}
		src := rapid.IntRange(0, 5).Draw(t, "srcTime")
		nested := rapid.Bool().Draw(t, "watchDir")
		task := Task{WorkingDir: dir, Targets: Strings{"out"}}
		if nested {
			touch("src/a", src)
			_ = os.Chtimes(filepath.Join(dir, "src"), base, base)
			task.Watch = Strings{"src"}
		} else {
			touch("a", src)
			task.Watch = Strings{"a"}
		}
		tgt := rapid.IntRange(-1, 5).Draw(t, "targetTime")
		if tgt >= 0 {
			touch("out", tgt)
		}
		if want := tgt > src; task.Skip() != want {
			t.Fatalf("Skip()=%v want %v", !want, want)
		}
	})
}

// Oracle: the documented spellings ("service"/"job") mean the same as the constants.
func TestRapidDocumentedType(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.SampledFrom([]string{"Service", "Job", "service", "job", "bogus"}).Draw(t, "type")
		var w Workflow
		if json.Unmarshal([]byte(`{"tasks":{"a":{"type":"`+s+`"}}}`), &w) != nil {
			return
		}
		a := w.Tasks["a"]
		if a.Validate() != nil {
			return
		}
		if g := a.GetType(); g != TaskTypeJob && g != TaskTypeService {
			t.Fatalf("type %q accepted; GetType=%q, restart policy %q", s, g, a.GetRestartPolicy())
		}
	})
}

func TestRapidEnvfileString(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		field := rapid.SampledFrom([]string{"watch", "targets", "args", "envfile"}).Draw(t, "field")
		var a Task
		if err := json.Unmarshal([]byte(`{"`+field+`":".env"}`), &a); err != nil {
			t.Fatalf("%s as a string: %v", field, err)
		}
	})
}

// Oracle: an absolute path is used as is, and every entry is NAME=value.
func TestRapidEnvfile(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		dir, _ := os.MkdirTemp("", "envf")
		defer os.RemoveAll(dir)
		line := rapid.SampledFrom([]string{"A=1", "A=1 ", "#c", "", "A"}).Draw(t, "line")
		abs := rapid.Bool().Draw(t, "absolute")
		_ = os.WriteFile(filepath.Join(dir, "f"), []byte(line+"\n"), 0o644)
		name := "f"
		if abs {
			name = filepath.Join(dir, "f")
		}
		env, err := Envfile{name}.Environ(dir)
		if err != nil {
			t.Fatalf("absolute=%v: %v", abs, err)
		}
		for _, e := range env {
			if !strings.Contains(e, "=") {
				t.Fatalf("line %q accepted as env entry %q", line, e)
			}
		}
	})
}
