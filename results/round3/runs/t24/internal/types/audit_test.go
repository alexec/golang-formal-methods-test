package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Sequential: the second task's environment overwrites the first one's.
func TestAudit_EnvfileAliasSequential(t *testing.T) {
	f := filepath.Join(t.TempDir(), "e")
	write(t, f, "X=1\nY=2\nZ=3\n")
	a := Task{Envfile: Envfile{f}, Env: EnvVars{"NAME": "a"}}
	b := Task{Envfile: Envfile{f}, Env: EnvVars{"NAME": "b"}}
	ea, _ := a.Environ()
	before := slices.Clone(ea)
	_, _ = b.Environ()
	if !slices.Equal(ea, before) {
		t.Errorf("task a environ changed from %v to %v", before, ea)
	}
}

func TestAudit_EnvfileAliasSpec(t *testing.T) {
	f := filepath.Join(t.TempDir(), "e")
	write(t, f, "X=1\nY=2\nZ=3\n")
	spec := Spec{Envfile: Envfile{f}}
	ea, _ := Environ(spec, Task{Env: EnvVars{"NAME": "a"}})
	before := slices.Clone(ea)
	_, _ = Environ(spec, Task{Env: EnvVars{"NAME": "b"}})
	if !slices.Equal(ea, before) {
		t.Errorf("environ changed from %v to %v", before, ea)
	}
}

func TestAudit_EnvfileAliasRace(t *testing.T) {
	f := filepath.Join(t.TempDir(), "e")
	write(t, f, "X=1\nY=2\nZ=3\n")
	var wg sync.WaitGroup
	for _, n := range []string{"a", "b"} {
		wg.Go(func() {
			for range 2000 {
				task := Task{Envfile: Envfile{f}, Env: EnvVars{"NAME": n}}
				e, _ := task.Environ()
				if e[3] != "NAME="+n {
					t.Errorf("task %s got %s", n, e[3])
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestAudit_EnvfileStaleCache(t *testing.T) {
	f := filepath.Join(t.TempDir(), "e")
	write(t, f, "X=1\n")
	st, _ := os.Stat(f)
	_, _ = readEnvfile(f)
	write(t, f, "X=2\n")
	os.Chtimes(f, st.ModTime(), st.ModTime())
	if e, _ := readEnvfile(f); e[0] != "X=2" {
		t.Errorf("same mtime+size: got %v", e)
	}
}

func TestAudit_SkipIgnoresFilesInWatchedDir(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "src"), 0o755)
	write(t, filepath.Join(d, "src/a.go"), "1")
	write(t, filepath.Join(d, "out"), "1")
	now := time.Now()
	os.Chtimes(filepath.Join(d, "src"), now.Add(-3*time.Hour), now.Add(-3*time.Hour))
	os.Chtimes(filepath.Join(d, "out"), now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	os.Chtimes(filepath.Join(d, "src/a.go"), now.Add(-1*time.Hour), now.Add(-1*time.Hour))
	task := Task{WorkingDir: d, Watch: Strings{"src"}, Targets: Strings{"out"}}
	if task.Skip() {
		t.Error("Skip()=true although src/a.go is 1h newer than target out")
	}
}

func TestAudit_Config(t *testing.T) {
	for _, s := range []string{
		`{"envfile":".env"}`, `{"command":null}`, `{"command":"echo  a"}`, `{"command":"echo a\necho b"}`,
		`{"ports":70000}`, `{"ports":-1}`, `{"ports":"70000"}`, `{"ports":8080}`,
		`{"readinessProbe":"http://localhost:80/h?period=500ms&initialDelay=100ms"}`,
		`{"readinessProbe":"http://localhost:80/h?perod=5s&failureThreshold=abc"}`,
		`{"readinessProbe":{}}`, `{"type":"service"}`, `{"type":"job"}`,
	} {
		var x Task
		err := json.Unmarshal([]byte(s), &x)
		t.Logf("%s => err=%v validate=%v cmd=%q ports=%+v type=%s probe=%+v", s, err, x.Validate(), []string(x.Command), []Port(x.Ports), x.GetType(), x.ReadinessProbe)
		if x.ReadinessProbe != nil {
			t.Logf("   period=%s initial=%s", x.ReadinessProbe.GetPeriod(), x.ReadinessProbe.GetInitialDelay())
		}
	}
	p := Probe{HTTPGet: &HTTPGetAction{Path: "/h"}}
	t.Logf("probe without port: GetURL=%s String=%s", p.HTTPGet.GetURL(), p)
	task := Task{WorkingDir: "/work", Envfile: Envfile{"/etc/hostname"}}
	_, err := task.Environ()
	t.Logf("absolute envfile: %v", err)
}
