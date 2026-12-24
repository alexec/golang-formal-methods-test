package types

import (
	"time"

	"github.com/kitproj/kit/internal/verified/envvar"
	"github.com/kitproj/kit/internal/verified/hook"
	"github.com/kitproj/kit/internal/verified/phase"
)

//lean:ensures result
func C_PortUnstring() bool {
	p := Port{}
	if err := p.Unstring("80:90"); err != nil || p.ContainerPort != 80 || p.HostPort != 90 {
		return false
	}
	q := Port{}
	if err := q.Unstring("65535"); err != nil || q.ContainerPort != 65535 || q.GetHostPort() != 65535 {
		return false
	}
	r := Port{}
	if err := r.Unstring("1:65535"); err != nil || r.HostPort != 65535 || r.ContainerPort != 1 {
		return false
	}
	return true
}

func portBad(s string) bool {
	p := Port{}
	err := p.Unstring(s)
	return err != nil
}

//lean:ensures result
func C_PortUnstringErrors() bool {
	return portBad("") && portBad("x") && portBad("65536") && portBad("-1") && portBad("80:") && portBad("80:x") &&
		portBad("x:80") && portBad("80:65536") && portBad("1:2:3") && portBad("80 ")
}

//lean:ensures result
func C_PortString() bool {
	return Port{ContainerPort: 80}.String() == "80" && Port{ContainerPort: 80, HostPort: 80}.String() == "80" &&
		Port{ContainerPort: 80, HostPort: 90}.String() == "80:90" && Port{ContainerPort: 80}.GetHostPort() == 80 &&
		Port{ContainerPort: 80, HostPort: 1}.GetHostPort() == 1
}

//lean:ensures result
func C_Ports() bool {
	p := Ports{{ContainerPort: 1, HostPort: 5}, {ContainerPort: 2}, {ContainerPort: 3, HostPort: 4}}
	m := p.Map()
	return len(m) == 3 && m[1] == 5 && m[2] == 2 && m[3] == 4 && p.Len() == 3 && p.Less(1, 0) && !p.Less(0, 1) && !p.Less(0, 0) && p.Less(2, 0)
}

//lean:ensures result
func C_PortsSwap() bool {
	p := Ports{{ContainerPort: 1}, {ContainerPort: 2}, {ContainerPort: 3}}
	p.Swap(0, 2)
	return p[0].ContainerPort == 3 && p[1].ContainerPort == 2 && p[2].ContainerPort == 1
}

//lean:ensures result
func C_EnvVar() bool {
	v := EnvVar{}
	if err := v.Unstring("A=b=c"); err != nil || v.Name != "A" || v.Value != "b=c" {
		return false
	}
	w := EnvVar{}
	if err := w.Unstring("A="); err != nil || w.Name != "A" || w.Value != "" {
		return false
	}
	x := EnvVar{}
	e1 := x.Unstring("A")
	e2 := x.Unstring("")
	if e1 == nil || e2 == nil {
		return false
	}
	s, err := v.String()
	return err == nil && s == "A=b=c"
}

//lean:ensures result
func C_IndexEq() bool {
	return envvar.IndexEq("") == -1 && envvar.IndexEq("abc") == -1 && envvar.IndexEq("=") == 0 && envvar.IndexEq("a=b=c") == 1 && envvar.IndexEq("abc=") == 3 && envvar.IndexEq("é=") == 2
}

//lean:ensures result
func C_EnvVarsEnviron() bool {
	e, err := EnvVars{"A": "1", "B": "x=y"}.Environ()
	n, err2 := EnvVars{}.Environ()
	return err == nil && len(e) == 2 && has(e, "A=1") && has(e, "B=x=y") && err2 == nil && len(n) == 0
}

//lean:ensures result
func C_Envfile() bool {
	e, err := Envfile{"e1", "e2"}.Environ("")
	d, err2 := Envfile{"e2", "e1"}.Environ("d")
	_, err3 := Envfile{"e1", "none"}.Environ("")
	return err == nil && same(e, "A=1", "B=x=y", "A=2") && err2 == nil && same(d, "A=2", "A=1", "B=x=y") && err3 != nil
}

// The later value wins: files before env, and the spec before the task.
//
//lean:ensures result
func C_Environ() bool {
	s := Spec{Env: EnvVars{"A": "s"}, Envfile: Envfile{"e2"}}
	t := Task{Env: EnvVars{"A": "t"}, Envfile: Envfile{"e2"}, WorkingDir: "d"}
	e, err := Environ(s, t)
	_, err2 := Environ(Spec{Envfile: Envfile{"none"}}, t)
	_, err3 := Environ(s, Task{Envfile: Envfile{"none"}})
	return err == nil && same(e, "A=2", "A=s", "A=2", "A=t") && err2 != nil && err3 != nil
}

//lean:ensures result
func C_HTTPGet() bool {
	return HTTPGetAction{}.GetProto() == "http" && HTTPGetAction{Scheme: "HTTPS"}.GetProto() == "https" &&
		HTTPGetAction{}.GetPort() == 80 && HTTPGetAction{Scheme: "https"}.GetPort() == 443 && HTTPGetAction{Scheme: "https", Port: 1}.GetPort() == 1 &&
		HTTPGetAction{Port: 8080}.GetPort() == 8080 &&
		HTTPGetAction{Path: "/x", Port: 8080}.GetURL() == "http://localhost:8080/x" && HTTPGetAction{Scheme: "HTTPS"}.GetURL() == "https://localhost:443"
}

//lean:ensures result
func C_HTTPGetUnstring() bool {
	a := HTTPGetAction{}
	err := a.Unstring("https://localhost:8443/healthz")
	b := HTTPGetAction{}
	err2 := b.Unstring("http://localhost/")
	return err == nil && a.Scheme == "https" && a.Port == 8443 && a.Path == "/healthz" && err2 == nil && b.Port == 0 && b.Path == "/" && b.Scheme == "http"
}

//lean:ensures result
func C_ProbeUnstring() bool {
	p := Probe{}
	err := p.Unstring("tcp://localhost:8080?successThreshold=2&failureThreshold=3")
	if err != nil || p.TCPSocket == nil || p.HTTPGet != nil || p.TCPSocket.Port != 8080 || p.SuccessThreshold != 2 || p.FailureThreshold != 3 {
		return false
	}
	q := Probe{}
	err = q.Unstring("https://localhost:81/p")
	return err == nil && q.TCPSocket == nil && q.HTTPGet != nil && q.HTTPGet.Port == 81 && q.HTTPGet.Path == "/p" && q.HTTPGet.Scheme == "https" &&
		q.SuccessThreshold == 0 && q.FailureThreshold == 0
}

//lean:ensures result
func C_ProbeString() bool {
	return Probe{TCPSocket: &TCPSocketAction{Port: 80}}.String() == "tcp://localhost:80" &&
		Probe{HTTPGet: &HTTPGetAction{Port: 80, Path: "/a"}}.String() == "http://localhost:80/a" &&
		Probe{TCPSocket: &TCPSocketAction{Port: 80}, SuccessThreshold: 2, FailureThreshold: 3}.String() == "tcp://localhost:80?failureThreshold=3&successThreshold=2" &&
		Probe{}.String() == ""
}

//lean:ensures result
func C_ProbeStringTimes() bool {
	return Probe{TCPSocket: &TCPSocketAction{Port: 80}, InitialDelaySeconds: 1, PeriodSeconds: 2}.String() == "tcp://localhost:80?initialDelay=1s&period=2s"
}

//lean:ensures result
func C_ProbeDefaults() bool {
	return Probe{}.GetPeriod() == 5*time.Second && Probe{}.GetInitialDelay() == 5*time.Second && Probe{PeriodSeconds: 2}.GetInitialDelay() == 2*time.Second &&
		Probe{PeriodSeconds: 2, InitialDelaySeconds: 7}.GetInitialDelay() == 7*time.Second && Probe{PeriodSeconds: 2}.GetPeriod() == 2*time.Second &&
		Probe{}.GetFailureThreshold() == 20 && Probe{FailureThreshold: 1}.GetFailureThreshold() == 1 && Probe{}.GetSuccessThreshold() == 1 && Probe{SuccessThreshold: 4}.GetSuccessThreshold() == 4
}

//lean:ensures result
func C_Grace() bool {
	a, b, c := &Spec{}, &Spec{TerminationGracePeriodSeconds: i32(7)}, &Spec{TerminationGracePeriodSeconds: i32(0)}
	return a.GetTerminationGracePeriod() == 3*time.Second && b.GetTerminationGracePeriod() == 7*time.Second && c.GetTerminationGracePeriod() == 0
}

func i32(n int32) *int32 { return &n }

func valid(t *Task) bool { return t.Validate() == nil }

//lean:ensures result
func C_Validate() bool {
	return valid(&Task{}) && valid(&Task{Command: Strings{"x"}}) && valid(&Task{Sh: "x"}) && valid(&Task{Image: "i", Command: Strings{"x"}}) && valid(&Task{Image: "i", Sh: "x"}) && valid(&Task{Manifests: Strings{"m"}}) && valid(&Task{Image: "i"}) &&
		!valid(&Task{Command: Strings{"x"}, Sh: "x"}) && !valid(&Task{Manifests: Strings{"m"}, Command: Strings{"x"}}) && !valid(&Task{Manifests: Strings{"m"}, Sh: "x"}) && !valid(&Task{Manifests: Strings{"m"}, Image: "i"}) && !valid(&Task{Image: "i", Command: Strings{"x"}, Sh: "x"})
}

//lean:ensures result
func C_TaskType() bool {
	a := &Task{}
	b := &Task{Ports: Ports{{ContainerPort: 1}}}
	c := &Task{LivenessProbe: &Probe{}}
	d := &Task{ReadinessProbe: &Probe{}}
	e := &Task{Type: TaskTypeJob, Ports: Ports{{ContainerPort: 1}}}
	f := &Task{Type: TaskTypeService}
	return a.GetType() == "Job" && b.GetType() == "Service" && c.GetType() == "Service" && d.GetType() == "Service" && e.GetType() == "Job" && f.GetType() == "Service"
}

//lean:ensures result
func C_RestartPolicy() bool {
	a := &Task{}
	b := &Task{Type: TaskTypeService}
	c := &Task{Type: TaskTypeService, RestartPolicy: "Never"}
	d := &Task{RestartPolicy: "Always"}
	e := &Task{RestartPolicy: "OnFailure"}
	return a.GetRestartPolicy() == "Never" && b.GetRestartPolicy() == "Always" && c.GetRestartPolicy() == "Never" && d.GetRestartPolicy() == "Always" && e.GetRestartPolicy() == "OnFailure"
}

//lean:ensures result
func C_ReadinessProbe() bool {
	a := &Task{}
	b := &Task{Ports: Ports{{ContainerPort: 1, HostPort: 2}, {ContainerPort: 3}}}
	c := &Task{Ports: Ports{{ContainerPort: 1}}, ReadinessProbe: &Probe{PeriodSeconds: 9}}
	p := b.GetReadinessProbe()
	q := c.GetReadinessProbe()
	return a.GetReadinessProbe() == nil && p != nil && p.TCPSocket != nil && p.TCPSocket.Port == 2 && q != nil && q.PeriodSeconds == 9 && q.TCPSocket == nil
}

//lean:ensures result
func C_LivenessProbe() bool {
	a := &Task{Ports: Ports{{ContainerPort: 1}}, ReadinessProbe: &Probe{PeriodSeconds: 9}}
	c := &Task{LivenessProbe: &Probe{PeriodSeconds: 8}}
	q := c.GetLivenessProbe()
	return a.GetLivenessProbe() == nil && q != nil && q.PeriodSeconds == 8
}

//lean:ensures result
func C_Command() bool {
	a := &Task{Sh: "echo", Args: Strings{"z"}}
	b := &Task{Command: Strings{"x", "y"}}
	c := &Task{}
	return same(a.GetCommand(), "sh", "-c", "echo") && same(b.GetCommand(), "x", "y") && len(c.GetCommand()) == 0
}

//lean:ensures result
func C_TaskString() bool {
	a := &Task{Image: "i", Command: Strings{"x"}}
	b := &Task{Command: Strings{"x", "y"}, Args: Strings{"z"}}
	c := &Task{Args: Strings{"z", "w"}}
	d := &Task{}
	return a.String() == "i" && b.String() == "x y" && c.String() == "z w" && d.String() == "noop"
}

//lean:ensures result
func C_HostPorts() bool {
	a := &Task{Ports: Ports{{ContainerPort: 1, HostPort: 2}, {ContainerPort: 3}}}
	p := a.GetHostPorts()
	return len(p) == 2 && p[0] == 2 && p[1] == 3
}

func skip(dir string, w, t Strings) bool {
	x := &Task{WorkingDir: dir, Watch: catS(nil, w...), Targets: catS(nil, t...)}
	return x.Skip()
}

// Skip is true only if all the targets exist and the oldest is newer than each source.
//
//lean:ensures result
func C_Skip() bool {
	return !skip("", Strings{"t1"}, nil) && skip("", Strings{"t1"}, Strings{"t2"}) && !skip("", Strings{"t2"}, Strings{"t1"}) && !skip("", Strings{"t2"}, Strings{"t2"}) &&
		!skip("", Strings{"t1"}, Strings{"t2", "none"}) && !skip("", Strings{"t2"}, Strings{"t1", "t3"}) && !skip("", Strings{"t2"}, Strings{"t3", "t1"}) &&
		!skip("", Strings{"t1", "t3"}, Strings{"t2"}) && !skip("", Strings{"t3", "t1"}, Strings{"t2"}) && skip("", Strings{"t2", "t1"}, Strings{"t4", "t3"}) &&
		skip("", nil, Strings{"t1"}) && skip("", Strings{"none"}, Strings{"t1"}) && !skip("", nil, Strings{"none"}) &&
		skip("d", Strings{"t1"}, Strings{"t3"}) && !skip("d", Strings{"t1"}, Strings{"t2"})
}

//lean:ensures result
func C_StalledTimeout() bool {
	a := &Task{}
	b := &Task{StalledTimeout: &zzDuration{Duration: 7 * time.Second}}
	return a.GetStalledTimeout() == 30*time.Second && b.GetStalledTimeout() == 7*time.Second
}

//lean:ensures result
func C_Lifecycle() bool {
	a := &Task{}
	b := &Task{Lifecycle: &Lifecycle{OnSuccess: "s", OnFailure: "f"}}
	return a.GetOnSuccess() == "" && a.GetOnFailure() == "" && b.GetOnSuccess() == "s" && b.GetOnFailure() == "f"
}

//lean:ensures result
func C_HasMutex() bool {
	a := &Task{}
	b := &Task{Mutex: "m"}
	return !a.HasMutex() && b.HasMutex()
}

//lean:ensures result
func C_StringsString() bool { return Strings{"a", "b"}.String() == "a b" && Strings{}.String() == "" }

//lean:ensures result
func C_Phase() bool {
	for _, p := range []string{"pending", "waiting", "starting", "failed", "cancelled", "", "other"} {
		a := phase.Blocked(p, true)
		b := phase.Blocked(p, false)
		if !a || !b {
			return false
		}
	}
	return phase.Blocked("running", true) && phase.Blocked("stalled", true) && !phase.Blocked("running", false) && !phase.Blocked("stalled", false) &&
		!phase.Blocked("succeeded", true) && !phase.Blocked("succeeded", false) && !phase.Blocked("skipped", true) && !phase.Blocked("skipped", false)
}

//lean:ensures result
func C_Hook() bool {
	return hook.ForTask(true, "s", "f") == "f" && hook.ForTask(false, "s", "f") == "s" && hook.ForTask(true, "s", "") == "" && hook.ForTask(false, "", "f") == "" &&
		hook.ForGraph(true, true, "s", "f") == "f" && hook.ForGraph(true, false, "s", "f") == "f" && hook.ForGraph(false, true, "s", "f") == "s" && hook.ForGraph(false, false, "s", "f") == "" &&
		hook.ForGraph(true, true, "s", "") == ""
}

// U_: proved for every input.

//lean:ensures result == ((p == "running" || p == "stalled") && job || p != "running" && p != "stalled" && p != "succeeded" && p != "skipped")
func U_Blocked(p string, job bool) bool { return phase.Blocked(p, job) }

//lean:ensures failed ==> result == f
//lean:ensures !failed ==> result == s
func U_ForTask(failed bool, s, f string) string { return hook.ForTask(failed, s, f) }

//lean:ensures failed ==> result == f
//lean:ensures !failed && completed ==> result == s
//lean:ensures !failed && !completed ==> result == ""
func U_ForGraph(failed, completed bool, s, f string) string {
	return hook.ForGraph(failed, completed, s, f)
}

//lean:ensures h == 0 ==> result == c
//lean:ensures h != 0 ==> result == h
func U_HostPort(c, h uint16) uint16 { return Port{ContainerPort: c, HostPort: h}.GetHostPort() }

//lean:ensures n == 0 ==> result == 20
//lean:ensures n != 0 ==> result == int(n)
func U_FailureThreshold(n int32) int { return Probe{FailureThreshold: n}.GetFailureThreshold() }

//lean:ensures n == 0 ==> result == 1
//lean:ensures n != 0 ==> result == int(n)
func U_SuccessThreshold(n int32) int { return Probe{SuccessThreshold: n}.GetSuccessThreshold() }

//lean:ensures n == 0 ==> result == 5000000000
//lean:ensures n != 0 ==> result == int64(n) * 1000000000
func U_Period(n int32) int64 { return int64(Probe{PeriodSeconds: n}.GetPeriod()) }
