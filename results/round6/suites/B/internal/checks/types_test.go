package checks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func parse[T any](t *testing.T, s string) T {
	t.Helper()
	var x T
	if err := json.Unmarshal([]byte(s), &x); err != nil {
		t.Errorf("%s: %v", s, err)
	}
	return x
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %#v, want %#v", what, got, want)
	}
}

func bad[T any](t *testing.T, in ...string) {
	t.Helper()
	for _, s := range in {
		var x T
		if err := json.Unmarshal([]byte(s), &x); err == nil {
			t.Errorf("%s: want an error, got %#v", s, x)
		}
	}
}

// roundTrip checks that x survives a marshal and an unmarshal.
func roundTrip[T any](t *testing.T, x T) {
	t.Helper()
	b, err := json.Marshal(x)
	if err != nil {
		t.Error(err)
		return
	}
	same(t, "round trip of "+string(b), parse[T](t, string(b)), x)
}

func TestTypesStrings(t *testing.T) {
	type S = types.Strings
	same(t, "array", parse[S](t, `["a b","c"]`), S{"a b", "c"})
	same(t, "words", parse[S](t, `"go run ."`), S{"go", "run", "."})
	same(t, "quoted", parse[S](t, `"echo \"a b\" c"`), S{"echo", "a b", "c"})
	same(t, "String", S{"a", "b"}.String(), "a b")
	bad[S](t, `5`, `[1]`, `{}`)
	roundTrip(t, S{"a b", "c"})
}

func TestTypesPorts(t *testing.T) {
	type P = types.Ports
	eq := func(what string, p P, want map[uint16]uint16) {
		t.Helper()
		same(t, what, p.Map(), want)
		if len(p) != len(want) {
			t.Errorf("%s: %d ports", what, len(p))
		}
	}
	eq("number", parse[P](t, `8080`), map[uint16]uint16{8080: 8080})
	eq("string", parse[P](t, `"8080"`), map[uint16]uint16{8080: 8080})
	eq("pair", parse[P](t, `"80:8080"`), map[uint16]uint16{80: 8080})
	eq("words", parse[P](t, `"80:8080 443"`), map[uint16]uint16{80: 8080, 443: 443})
	eq("array", parse[P](t, `["80:8080","443"]`), map[uint16]uint16{80: 8080, 443: 443})
	eq("objects", parse[P](t, `[{"containerPort":80,"hostPort":8080},{"containerPort":443}]`), map[uint16]uint16{80: 8080, 443: 443})
	bad[P](t, `"x"`, `"80:x"`, `"x:80"`, `"1:2:3"`, `"70000"`, `["1:2:3"]`)
	roundTrip(t, P{{ContainerPort: 80, HostPort: 8080}, {ContainerPort: 443, HostPort: 443}})
	same(t, "String", types.Port{ContainerPort: 80, HostPort: 8080}.String(), "80:8080")
	same(t, "String one", types.Port{ContainerPort: 80}.String(), "80")
	p := P{{HostPort: 3}, {HostPort: 1}, {HostPort: 2}}
	sort.Sort(p)
	same(t, "sorted", p, P{{HostPort: 1}, {HostPort: 2}, {HostPort: 3}})
	task := types.Task{Ports: P{{ContainerPort: 80, HostPort: 8080}, {ContainerPort: 443}}}
	same(t, "host ports", task.GetHostPorts(), []uint16{8080, 443})
}

func TestTypesEnv(t *testing.T) {
	type E = types.EnvVars
	same(t, "map", parse[E](t, `{"A":"1","B":"x=y"}`), E{"A": "1", "B": "x=y"})
	same(t, "strings", parse[E](t, `["A=1","B=x=y","C="]`), E{"A": "1", "B": "x=y", "C": ""})
	same(t, "objects", parse[E](t, `[{"name":"A","value":"1"}]`), E{"A": "1"})
	bad[E](t, `["A"]`, `5`)
	roundTrip(t, E{"A": "1", "B": "x=y"})
	roundTrip(t, types.EnvVar{Name: "A", Value: "b=c d"})
	l, err := E{"A": "1", "B": "x=y"}.Environ()
	sort.Strings(l)
	if err != nil {
		t.Error(err)
	}
	same(t, "Environ", l, []string{"A=1", "B=x=y"})

	dir := t.TempDir()
	for n, s := range map[string]string{"1": "#c\n\nA=1\n  B=2  \n # d\nC=a # b", "2": "D=4\n"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l, err = types.Envfile{"1", "2"}.Environ(dir)
	if err != nil {
		t.Error(err)
	}
	same(t, "Envfile", l, []string{"A=1", "B=2", "C=a # b", "D=4"})
	if _, err = (types.Envfile{"3"}).Environ(dir); err == nil {
		t.Error("a missing env file must be an error")
	}
}

func TestTypesProbe(t *testing.T) {
	type P = types.Probe
	p := parse[P](t, `"http://localhost:8080/ready?initialDelay=3s&period=2s&successThreshold=4&failureThreshold=5"`)
	want := P{HTTPGet: &types.HTTPGetAction{Scheme: "http", Port: 8080, Path: "/ready"}, InitialDelaySeconds: 3, PeriodSeconds: 2, SuccessThreshold: 4, FailureThreshold: 5}
	same(t, "http probe", p, want)
	same(t, "probe object", parse[P](t, `{"httpGet":{"scheme":"http","port":8080,"path":"/ready"},"initialDelaySeconds":3,"periodSeconds":2,"successThreshold":4,"failureThreshold":5}`), want)
	same(t, "tcp probe", parse[P](t, `"tcp://localhost:99"`), P{TCPSocket: &types.TCPSocketAction{Port: 99}})
	same(t, "tcp object", parse[P](t, `{"tcpSocket":{"port":99}}`), P{TCPSocket: &types.TCPSocketAction{Port: 99}})
	bad[P](t, `5`, `"http://a b"`)
	roundTrip(t, want)
	roundTrip(t, P{TCPSocket: &types.TCPSocketAction{Port: 99}, PeriodSeconds: 90})
	same(t, "delays", []time.Duration{want.GetInitialDelay(), want.GetPeriod()}, []time.Duration{3 * time.Second, 2 * time.Second})
	same(t, "thresholds", []int{want.GetSuccessThreshold(), want.GetFailureThreshold()}, []int{4, 5})
	d := P{}
	same(t, "default thresholds", []int{d.GetSuccessThreshold(), d.GetFailureThreshold()}, []int{1, 20})
	same(t, "default delays", []time.Duration{d.GetInitialDelay(), d.GetPeriod()}, []time.Duration{5 * time.Second, 5 * time.Second})
	d.PeriodSeconds = 2
	same(t, "initial delay defaults to period", d.GetInitialDelay(), 2*time.Second)
	for _, c := range []struct {
		a    types.HTTPGetAction
		want string
	}{
		{types.HTTPGetAction{}, "http://localhost:80"},
		{types.HTTPGetAction{Scheme: "HTTPS", Path: "/x"}, "https://localhost:443/x"},
		{types.HTTPGetAction{Scheme: "https", Port: 8443, Path: "/x"}, "https://localhost:8443/x"},
		{types.HTTPGetAction{Port: 81, Path: "/x"}, "http://localhost:81/x"},
	} {
		same(t, "GetURL", c.a.GetURL(), c.want)
	}
}

func TestTypesTask(t *testing.T) {
	probe := &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 7}}
	ports := types.Ports{{ContainerPort: 80, HostPort: 8080}, {ContainerPort: 81}}
	for name, c := range map[string]struct {
		task    types.Task
		typ     types.TaskType
		restart string
	}{
		"job":        {types.Task{}, "Job", "Never"},
		"ports":      {types.Task{Ports: ports}, "Service", "Always"},
		"liveness":   {types.Task{LivenessProbe: probe}, "Service", "Always"},
		"readiness":  {types.Task{ReadinessProbe: probe}, "Service", "Always"},
		"explicit":   {types.Task{Type: "Job", Ports: ports}, "Job", "Never"},
		"service":    {types.Task{Type: "Service"}, "Service", "Always"},
		"policy":     {types.Task{Type: "Service", RestartPolicy: "Never"}, "Service", "Never"},
		"policy job": {types.Task{RestartPolicy: "OnFailure"}, "Job", "OnFailure"},
	} {
		same(t, name+" type", c.task.GetType(), c.typ)
		same(t, name+" restart policy", c.task.GetRestartPolicy(), c.restart)
	}
	x := types.Task{Ports: ports}
	same(t, "default readiness", x.GetReadinessProbe(), &types.Probe{TCPSocket: &types.TCPSocketAction{Port: 8080}})
	x.ReadinessProbe = probe
	same(t, "own readiness", x.GetReadinessProbe(), probe)
	if x.GetLivenessProbe() != nil || (&types.Task{}).GetReadinessProbe() != nil {
		t.Error("want no probe")
	}
	x.LivenessProbe = probe
	same(t, "own liveness", x.GetLivenessProbe(), probe)
	same(t, "default stall", x.GetStalledTimeout(), 30*time.Second)
	x.StalledTimeout = dur(time.Second)
	same(t, "own stall", x.GetStalledTimeout(), time.Second)
	same(t, "sh", (&types.Task{Sh: "a b"}).GetCommand(), types.Strings{"sh", "-c", "a b"})
	same(t, "command", (&types.Task{Command: types.Strings{"a"}}).GetCommand(), types.Strings{"a"})
	same(t, "no command", len((&types.Task{Image: "x"}).GetCommand()), 0)
	s := types.Spec{}
	same(t, "default grace", s.GetTerminationGracePeriod(), 3*time.Second)
	s.TerminationGracePeriodSeconds = one()
	same(t, "own grace", s.GetTerminationGracePeriod(), time.Second)
	zero := int32(0)
	s.TerminationGracePeriodSeconds = &zero
	same(t, "zero grace", s.GetTerminationGracePeriod(), time.Duration(0))

	c, m := types.Strings{"x"}, types.Strings{"m"}
	for _, v := range []struct {
		task types.Task
		ok   bool
	}{
		{types.Task{}, true}, {types.Task{Command: c}, true}, {types.Task{Sh: "x"}, true}, {types.Task{Image: "i"}, true},
		{types.Task{Image: "i", Command: c}, true}, {types.Task{Image: "i", Sh: "x"}, true}, {types.Task{Manifests: m}, true},
		{types.Task{Command: c, Sh: "x"}, false}, {types.Task{Image: "i", Command: c, Sh: "x"}, false},
		{types.Task{Manifests: m, Command: c}, false}, {types.Task{Manifests: m, Sh: "x"}, false}, {types.Task{Manifests: m, Image: "i"}, false},
	} {
		if err := v.task.Validate(); (err == nil) != v.ok {
			t.Errorf("Validate(%+v) = %v", v.task, err)
		}
	}
}

func TestTypesWorkflow(t *testing.T) {
	task := `{"command":"go run .","dependencies":"b c","ports":"80:8080","env":{"A":"1"},"watch":"src","targets":["o"],"mutex":"m","semaphore":"s",
	 "restartPolicy":"Never","stalledTimeout":"5s","log":"l","workingDir":"w","lifecycle":{"onSuccess":"x","onFailure":"y"},"envfile":[".env"],"type":"Job","image":"i","args":["1"]}`
	wf := parse[types.Workflow](t, `{"tasks":{"a":`+task+`},"semaphores":{"s":2},"env":["E=1"],"envfile":["f"],"terminationGracePeriodSeconds":9,"port":7,"lifecycle":{"onSuccess":"p","onFailure":"q"}}`)
	a := wf.Tasks["a"]
	want := types.Task{Command: types.Strings{"go", "run", "."}, Dependencies: types.Strings{"b", "c"}, Ports: types.Ports{{ContainerPort: 80, HostPort: 8080}},
		Env: types.EnvVars{"A": "1"}, Watch: types.Strings{"src"}, Targets: types.Strings{"o"}, Mutex: "m", Semaphore: "s", RestartPolicy: "Never",
		StalledTimeout: dur(5 * time.Second), Log: "l", WorkingDir: "w", Lifecycle: &types.Lifecycle{OnSuccess: "x", OnFailure: "y"},
		Envfile: types.Envfile{".env"}, Type: "Job", Image: "i", Args: types.Strings{"1"}}
	same(t, "task", a, want)
	same(t, "task hooks", []string{a.GetOnSuccess(), a.GetOnFailure()}, []string{"x", "y"})
	same(t, "no hooks", (&types.Task{}).GetOnSuccess()+(&types.Task{}).GetOnFailure(), "")
	same(t, "spec", []any{wf.Semaphores["s"], wf.Env["E"], wf.Envfile[0], *wf.TerminationGracePeriodSeconds, *wf.Port, wf.Lifecycle.GetOnSuccess(), wf.Lifecycle.GetOnFailure()},
		[]any{2, "1", "f", int32(9), uint16(7), "p", "q"})
	old := parse[types.Workflow](t, `{"apiVersion":"kit/v1","kind":"Tasks","metadata":{"name":"n"},"spec":{"tasks":[{"name":"a","sh":"x"},{"name":"b","sh":"y","dependencies":["a"]}]}}`)
	same(t, "legacy", old.Tasks, types.Tasks{"a": {Sh: "x"}, "b": {Sh: "y", Dependencies: types.Strings{"a"}}})
	bad[types.Workflow](t, `{"tasks":5}`, `{"tasks":{"a":{"ports":"x"}}}`)
}
