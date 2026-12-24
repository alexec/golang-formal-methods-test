package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/kitproj/kit/internal/types"
)

func dead(pid int) bool {
	if syscall.Kill(pid, 0) == syscall.ESRCH {
		return true
	}
	// an orphan may stay a zombie when nothing reaps it
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return strings.Contains(string(b), ") Z ")
}

func parse[T any](s string) (T, string) {
	var x T
	if err := json.Unmarshal([]byte(s), &x); err != nil {
		return x, "error"
	}
	return x, ""
}

func show(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "error"
	}
	return string(b)
}

// typeValues records how the workflow format is read
func typeValues(d *driver) {
	for i, s := range []string{`8080`, `"8080"`, `"80:8080"`, `"80:8080 90"`, `["80:8080","90:90"]`, `[{"containerPort":80,"hostPort":81},{"containerPort":82}]`, `"x"`, `"1:2:3"`, `"70000"`, `"80:x"`} {
		p, e := parse[types.Ports](s)
		if e != "" {
			d.val(fmt.Sprintf("ports%d", i), e)
			continue
		}
		var l []string
		for _, x := range p {
			l = append(l, fmt.Sprintf("%d>%d", x.ContainerPort, x.GetHostPort()))
		}
		var m []string
		for k, v := range p.Map() {
			m = append(m, fmt.Sprintf("%d>%d", k, v))
		}
		sort.Strings(m)
		t := types.Task{Ports: p}
		d.val(fmt.Sprintf("ports%d", i), strings.Join(l, " ")+" map "+strings.Join(m, " ")+" json "+show(p)+" host "+fmt.Sprint(t.GetHostPorts()))
	}
	for i, s := range []string{`"a \"b c\" d"`, `["a","b c"]`, `"a"`, `5`, `"a \"b"`} {
		p, e := parse[types.Strings](s)
		d.val(fmt.Sprintf("strings%d", i), e+strings.Join(p, "|"))
	}
	for i, s := range []string{`"A=1"`, `"A=b=c"`, `"A="`, `"A"`, `"=x"`, `{"name":"A","value":"v=w"}`} {
		p, e := parse[types.EnvVar](s)
		d.val(fmt.Sprintf("envvar%d", i), e+p.Name+","+p.Value)
	}
	for i, s := range []string{`["A=1","B=2","A=3"]`, `{"A":"1","B":"x=y"}`} {
		p, e := parse[types.EnvVars](s)
		env, _ := p.Environ()
		sort.Strings(env)
		d.val(fmt.Sprintf("envvars%d", i), e+strings.Join(env, " "))
	}
	for i, s := range []string{
		`"tcp://localhost:90"`,
		`"http://localhost:90/p?period=7s&initialDelay=2s&successThreshold=3&failureThreshold=4"`,
		`"https://localhost/x"`, `"http:///y"`, `"http://localhost:90?period=1m"`,
		`{"httpGet":{"port":91,"path":"/z","scheme":"HTTPS"},"periodSeconds":9,"initialDelaySeconds":8,"successThreshold":7,"failureThreshold":6}`,
		`{"tcpSocket":{"port":92}}`} {
		p, e := parse[types.Probe](s)
		target := "none"
		if p.TCPSocket != nil {
			target = fmt.Sprint("tcp ", p.TCPSocket.Port)
		}
		if p.HTTPGet != nil {
			target = p.HTTPGet.GetURL()
		}
		d.val(fmt.Sprintf("probe%d", i), fmt.Sprint(e, target, " ", p.GetInitialDelay(), " ", p.GetPeriod(), " ", p.GetSuccessThreshold(), " ", p.GetFailureThreshold(), " ", p.String()))
	}
	for i, s := range []string{
		`{}`, `{"ports":"80"}`, `{"livenessProbe":"tcp://:1"}`, `{"readinessProbe":"tcp://:1","ports":"80"}`, `{"type":"Job","ports":"80:81"}`,
		`{"type":"Service"}`, `{"restartPolicy":"OnFailure","ports":"80"}`, `{"restartPolicy":"Always"}`,
		`{"command":"a b","args":"c"}`, `{"sh":"x y"}`, `{"stalledTimeout":"5s","image":"i"}`, `{"mutex":"m","args":"q r"}`} {
		t, e := parse[types.Task](s)
		ready := "-"
		if p := t.GetReadinessProbe(); p != nil {
			ready = p.String()
		}
		live := "-"
		if p := t.GetLivenessProbe(); p != nil {
			live = p.String()
		}
		d.val(fmt.Sprintf("task%d", i), fmt.Sprintf("%s%s %s ready %s live %s stall %s cmd %q str %q mutex %v", e, t.GetType(), t.GetRestartPolicy(), ready, live, t.GetStalledTimeout(), []string(t.GetCommand()), t.String(), t.HasMutex()))
	}
	for i, s := range []string{
		`{"tasks":{"a":{"sh":"x"}},"terminationGracePeriodSeconds":7,"port":3}`,
		`{"apiVersion":"kit/v1","kind":"Tasks","spec":{"tasks":[{"name":"a","sh":"x"},{"name":"b","sh":"y","dependencies":"a"}]}}`,
		`{"tasks":[{"name":"a","sh":"z"}],"semaphores":{"s":2}}`, `{"tasks":{"a":3}}`} {
		w, e := parse[types.Workflow](s)
		spec := types.Spec(w)
		var l []string
		for n, t := range w.Tasks {
			l = append(l, n+":"+t.Sh+":"+t.Dependencies.String())
		}
		sort.Strings(l)
		port := 0
		if w.Port != nil {
			port = int(*w.Port)
		}
		d.val(fmt.Sprintf("workflow%d", i), fmt.Sprint(e, strings.Join(l, " "), " ", spec.GetTerminationGracePeriod(), " ", port, " ", w.Semaphores["s"]))
	}
	// targets
	now := time.Now()
	for n, age := range map[string]int{"s": 20, "s2": 5, "t": 10, "t2": 30} {
		d.touch(n)
		at := now.Add(-time.Duration(age) * time.Minute)
		must(os.Chtimes(n, at, at))
	}
	for i, s := range []string{`{}`, `{"targets":"t"}`, `{"targets":"t","watch":"s"}`, `{"targets":"t","watch":"s s2"}`, `{"targets":"t t2","watch":"s"}`, `{"targets":"t no","watch":"s"}`, `{"watch":"s"}`} {
		t, _ := parse[types.Task](s)
		d.val(fmt.Sprintf("skip%d", i), t.Skip())
	}
}
