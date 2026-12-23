package proc

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

var quiet = log.New(io.Discard, "", 0)

func grace(n int32) types.Spec { return types.Spec{TerminationGracePeriodSeconds: &n} }

func TestHostGracefulShutdown(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	p := New("a", types.Task{Sh: `trap 'sleep 0.3; touch clean; exit 0' TERM; touch ready; while :; do sleep 0.1; done`}, quiet, grace(3))
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx, io.Discard, io.Discard) }()
	for i := 0; i < 100; i++ {
		if _, err := os.Stat("ready"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	begin := time.Now()
	cancel()
	err := <-done
	d := time.Since(begin)
	time.Sleep(500 * time.Millisecond)
	if _, serr := os.Stat("clean"); serr != nil {
		t.Errorf("TERM trap did not complete; Run returned %v after %v (grace 3s)", err, d)
	}
}

func TestHostRunWaitsForGroup(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	p := New("a", types.Task{Sh: `sh -c 'trap "" TERM; echo $$ > pid; while :; do sleep 0.1; done' >/dev/null 2>&1 & wait`}, quiet, grace(1))
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx, io.Discard, io.Discard) }()
	time.Sleep(500 * time.Millisecond)
	cancel()
	<-done
	b, _ := os.ReadFile("pid")
	var pid int
	fmt.Sscan(string(b), &pid)
	if pid > 0 && syscall.Kill(pid, 0) == nil {
		t.Errorf("Run returned but group member %d is alive; only a detached goroutine will SIGKILL it", pid)
	}
	time.Sleep(1500 * time.Millisecond)
	t.Logf("after grace: kill(pid,0)=%v", syscall.Kill(pid, 0))
}

func TestCreatePortsTwoHostPorts(t *testing.T) {
	c := &container{Task: types.Task{Ports: types.Ports{{ContainerPort: 80, HostPort: 8080}, {ContainerPort: 80, HostPort: 8081}}}}
	_, b, err := c.createPorts()
	if err != nil || len(b["80/tcp"]) != 2 {
		t.Errorf("bindings %v err=%v, want 8080 and 8081", b, err)
	}
}

func TestCreateBindsUnknownVolume(t *testing.T) {
	c := &container{Task: types.Task{VolumeMounts: []types.VolumeMount{{Name: "typo", MountPath: "/d"}}}}
	if b, err := c.createBinds(); err == nil {
		t.Errorf("mount of unknown volume accepted, binds=%v", b)
	}
}

// fake docker daemon on loopback
type docker struct {
	mu        sync.Mutex
	calls     []string
	exists    bool
	labels    map[string]string
	buildBody string
	logBody   []byte
	removed   int
}

func (d *docker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := r.URL.Path
	if strings.HasPrefix(p, "/v1.") {
		p = p[strings.Index(p[1:], "/")+1:]
	}
	d.calls = append(d.calls, r.Method+" "+p)
	w.Header().Set("Api-Version", "1.44")
	js := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
	switch {
	case p == "/containers/json":
		if d.exists {
			js([]any{map[string]any{"Id": "cid", "Names": []string{"/a"}, "Labels": d.labels}})
		} else {
			js([]any{})
		}
	case p == "/build":
		io.Copy(io.Discard, r.Body)
		io.WriteString(w, d.buildBody)
	case p == "/containers/create":
		if d.exists {
			w.WriteHeader(409)
			js(map[string]string{"message": "conflict"})
			return
		}
		var b struct{ Labels map[string]string }
		json.NewDecoder(r.Body).Decode(&b)
		d.exists, d.labels = true, b.Labels
		w.WriteHeader(201)
		js(map[string]any{"Id": "cid"})
	case strings.HasSuffix(p, "/start"):
		w.WriteHeader(204)
	case strings.HasSuffix(p, "/logs"):
		w.Write(d.logBody)
	case strings.HasSuffix(p, "/wait"):
		js(map[string]any{"StatusCode": 0})
	case r.Method == "DELETE":
		d.exists = false
		d.removed++
		w.WriteHeader(204)
	case strings.HasSuffix(p, "/stop"):
		w.WriteHeader(204)
	default:
		js(map[string]any{})
	}
}

func (d *docker) called(s string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return strings.Contains(strings.Join(d.calls, "\n"), s)
}

func startDocker(t *testing.T, d *docker) {
	s := httptest.NewServer(d)
	t.Cleanup(func() { time.Sleep(200 * time.Millisecond); s.Close() })
	t.Setenv("DOCKER_HOST", "tcp://"+s.Listener.Addr().String())
	t.Setenv("DOCKER_CONFIG", t.TempDir())
}

func runC(t *testing.T, task types.Task, spec types.Spec) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	err := New("a", task, quiet, spec).Run(ctx, &out, &out)
	return out.String(), err
}

func frame(s string) []byte {
	h := make([]byte, 8)
	h[0] = 1
	binary.BigEndian.PutUint32(h[4:], uint32(len(s)))
	return append(h, s...)
}

func TestDockerControl(t *testing.T) {
	d := &docker{logBody: frame("hello\n")}
	startDocker(t, d)
	if out, err := runC(t, types.Task{Image: "img", ImagePullPolicy: "Never"}, types.Spec{}); err != nil || out != "hello\n" {
		t.Errorf("%q %v", out, err)
	}
}

func TestDockerTTYLogs(t *testing.T) {
	d := &docker{logBody: []byte("hello from a tty\r\n")} // TTY log streams are raw, not framed
	startDocker(t, d)
	if out, err := runC(t, types.Task{Image: "img", ImagePullPolicy: "Never", TTY: true}, types.Spec{}); !strings.Contains(out, "hello") {
		t.Errorf("output lost: %q err=%v", out, err)
	}
}

func TestDockerBuildFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	os.Mkdir("img", 0755)
	os.WriteFile("img/Dockerfile", []byte("FROM scratch\nRUN false\n"), 0644)
	d := &docker{buildBody: `{"errorDetail":{"code":1,"message":"RUN false returned 1"},"error":"RUN false returned 1"}` + "\n"}
	startDocker(t, d)
	_, err := runC(t, types.Task{Image: "img"}, types.Spec{})
	if err == nil || d.called("/containers/create") {
		t.Errorf("build failed but err=%v, container created=%v", err, d.called("/containers/create"))
	}
}

func TestDockerIfNotPresent(t *testing.T) {
	d := &docker{}
	startDocker(t, d)
	_, err := runC(t, types.Task{Image: "img", ImagePullPolicy: "IfNotPresent"}, types.Spec{})
	if d.called("POST /images/create") {
		t.Errorf("image is present, but pulled (err=%v); inspected first=%v", err, d.called("GET /images/img"))
	}
}

func TestDockerSpecEnvChange(t *testing.T) {
	d := &docker{}
	startDocker(t, d)
	task := types.Task{Image: "img", ImagePullPolicy: "Never"}
	runC(t, task, types.Spec{Env: types.EnvVars{"A": "1"}})
	_, err := runC(t, task, types.Spec{Env: types.EnvVars{"A": "2"}})
	if d.removed == 0 {
		t.Errorf("workflow env A changed 1->2, container with A=1 reused (err=%v)", err)
	}
}

// fake Kubernetes API on loopback
func startK8s(t *testing.T, existing bool) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		res := func(gv, name, kind string) {
			fmt.Fprintf(w, `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":%q,"resources":[{"name":%q,"kind":%q,"namespaced":true,"verbs":["get"]}]}`, gv, name, kind)
		}
		switch {
		case r.URL.Path == "/apis/apps/v1":
			res("apps/v1", "deployments", "Deployment")
		case r.URL.Path == "/api/v1":
			res("v1", "configmaps", "ConfigMap")
		case r.Method == "GET" && !existing:
			w.WriteHeader(404)
			io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		case r.Method == "GET": // stays, e.g. held by a finalizer
			io.WriteString(w, `{"kind":"ConfigMap","apiVersion":"v1","metadata":{"name":"m","namespace":"default"}}`)
		case r.Method == "DELETE":
			io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
		default:
			io.Copy(w, r.Body)
		}
	}))
	t.Cleanup(s.Close)
	f := t.TempDir() + "/kubeconfig"
	os.WriteFile(f, []byte(fmt.Sprintf(`{apiVersion: v1, kind: Config, current-context: c, contexts: [{name: c, context: {cluster: c, user: u}}], users: [{name: u, user: {}}], clusters: [{name: c, cluster: {server: "%s"}}]}`, s.URL)), 0600)
	t.Setenv("KUBECONFIG", f)
}

func k8sRun(t *testing.T, ctx context.Context, manifest string) error {
	f := t.TempDir() + "/m.yaml"
	os.WriteFile(f, []byte(manifest), 0644)
	return New("a", types.Task{Manifests: types.Strings{f}}, quiet, types.Spec{}).Run(ctx, io.Discard, io.Discard)
}

const cm = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: m}\n"

func TestK8sControl(t *testing.T) {
	startK8s(t, false)
	if err := k8sRun(t, context.Background(), cm); err != nil {
		t.Error(err)
	}
}

func TestK8sEmptyDocument(t *testing.T) {
	startK8s(t, false)
	if err := k8sRun(t, context.Background(), cm+"---\n# nothing here\n"); err != nil {
		t.Error(err)
	}
}

func TestK8sDeleteWaitStopsOnCancel(t *testing.T) {
	startK8s(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- k8sRun(t, ctx, cm) }()
	select {
	case err := <-done:
		t.Log(err)
	case <-time.After(6 * time.Second):
		t.Error("Run still in the delete loop 5s after the context ended")
	}
}

func TestK8sMatchExpressions(t *testing.T) {
	if os.Getenv("AUDIT_CHILD") == "" {
		c := exec.Command(os.Args[0], "-test.run=^TestK8sMatchExpressions$")
		c.Env = append(os.Environ(), "AUDIT_CHILD=1")
		if out, err := c.CombinedOutput(); err != nil {
			t.Errorf("%v\n%.300s", err, out)
		}
		return
	}
	startK8s(t, false)
	if err := k8sRun(t, context.Background(), `
apiVersion: apps/v1
kind: Deployment
metadata: {name: d}
spec:
  selector: {matchExpressions: [{key: app, operator: In, values: [d]}]}
  template: {metadata: {labels: {app: d}}, spec: {containers: []}}
`); err != nil {
		t.Error(err)
	}
}
