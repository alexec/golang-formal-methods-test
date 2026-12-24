package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kitproj/kit/internal"
	"github.com/kitproj/kit/internal/types"
)

// again runs the engine once more, on the same fake server
func (d *driver) again() bool {
	// its processes record elsewhere: the trace has ended
	dir := d.dir + "/again"
	must(os.MkdirAll(dir, 0o755))
	must(os.WriteFile(dir+"/ev.sh", []byte(prelude), 0o644))
	must(os.Setenv("KD", dir))
	wf := &types.Workflow{}
	must(json.Unmarshal(d.workflow(), wf))
	ctx, cancel := context.WithTimeout(context.Background(), patience/2)
	defer cancel()
	for try := 0; ; try++ {
		err := internal.RunSubgraph(ctx, cancel, 0, false, log.New(d.log, "", 0), wf, fields(d.s.req), nil)
		if err == nil || try == 20 || !strings.Contains(err.Error(), "too many open files") {
			return err == nil
		}
		time.Sleep(time.Second)
	}
}

// ---- a fake Docker daemon

type box struct {
	labels map[string]string
	stop   chan bool
}

type docker struct {
	d      *driver
	mu     sync.Mutex
	calls  []string
	boxes  map[string]*box
	exit   int
	serve  bool // runs until stopped
	serves bool // is that kind of container
	events bool // record start and end for the model
	create struct {
		Env, Cmd, Entrypoint []string
		User, WorkingDir     string
		Image, Hostname      string
		Tty                  bool
		ExposedPorts         map[string]any
		Labels               map[string]string
		HostConfig           struct {
			Binds        []string
			PortBindings map[string][]struct{ HostPort string }
		}
	}
}

func (k *docker) call(s string) { k.calls = append(k.calls, s) }
func (k *docker) taken() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := strings.Join(k.calls, " ")
	k.calls = nil
	return s
}

func (k *docker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := regexp.MustCompile(`^/v[0-9.]+/`).ReplaceAllString(r.URL.Path, "/")
	w.Header().Set("Api-Version", "1.43")
	w.Header().Set("Ostype", "linux")
	w.Header().Set("Content-Type", "application/json")
	k.mu.Lock()
	unlock := sync.OnceFunc(k.mu.Unlock)
	defer unlock()
	parts := strings.Split(strings.Trim(path, "/"), "/")
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	find := func(i int) *box {
		if len(parts) > i {
			if b := k.boxes[strings.TrimPrefix(parts[i], "id-")]; b != nil {
				return b
			}
		}
		w.WriteHeader(404)
		reply(obj{"message": "no such container"})
		return nil
	}
	switch {
	case path == "/_ping":
	case path == "/info":
		reply(obj{})
	case path == "/containers/json":
		l := []obj{{"Id": "other", "Names": []string{"/other"}}}
		for n, b := range k.boxes {
			l = append(l, obj{"Id": "id-" + n, "Names": []string{"/" + n}, "Labels": b.labels})
		}
		reply(l)
	case path == "/images/create":
		k.call("pull:" + r.URL.Query().Get("fromImage") + ":" + r.URL.Query().Get("tag"))
		reply(obj{"status": "ok"})
	case path == "/build":
		_, _ = io.Copy(io.Discard, r.Body)
		k.call("build:" + r.URL.Query().Get("t"))
		reply(obj{"stream": "ok"})
	case path == "/containers/create":
		n := r.URL.Query().Get("name")
		if k.boxes[n] != nil {
			w.WriteHeader(409)
			reply(obj{"message": "conflict"})
			return
		}
		must(json.NewDecoder(r.Body).Decode(&k.create))
		k.boxes[n] = &box{labels: k.create.Labels}
		k.call("create:" + n)
		w.WriteHeader(201)
		reply(obj{"Id": "id-" + n})
	case r.Method == "DELETE":
		if b := find(1); b != nil {
			k.call("remove")
			delete(k.boxes, strings.TrimPrefix(parts[1], "id-"))
			w.WriteHeader(204)
		}
	case strings.HasSuffix(path, "/start"):
		if b := find(1); b != nil {
			b.stop = make(chan bool)
			k.call("start")
			if k.events {
				k.d.ev("start", "a", 0)
			}
			w.WriteHeader(204)
		}
	case strings.HasSuffix(path, "/logs"):
		if b := find(1); b != nil {
			unlock()
			w.Header().Set("Content-Type", "application/vnd.docker.raw-stream")
			for i, s := range []string{"box-out\n", "box-err\n"} {
				h := make([]byte, 8)
				h[0] = byte(i + 1)
				binary.BigEndian.PutUint32(h[4:], uint32(len(s)))
				_, _ = w.Write(append(h, s...))
			}
			w.(http.Flusher).Flush()
			if k.serve {
				select {
				case <-b.stop:
				case <-r.Context().Done():
				}
			}
		}
	case strings.HasSuffix(path, "/wait"):
		if b := find(1); b != nil {
			unlock()
			if k.serves {
				select {
				case <-b.stop:
				case <-r.Context().Done():
				}
			} else if k.events {
				k.d.ev("end", "a", k.exit)
			}
			reply(obj{"StatusCode": k.exit})
		}
	case strings.HasSuffix(path, "/stop"):
		if b := find(1); b != nil {
			if k.serve {
				k.call("stop:" + r.URL.Query().Get("t"))
				close(b.stop)
				k.serve = false
				k.d.ev("dead", "a", 0)
			}
			w.WriteHeader(204)
		}
	default:
		w.WriteHeader(404)
		reply(obj{"message": "not supported"})
	}
}

func listen(h http.Handler) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(err)
	go func() { _ = http.Serve(l, h) }()
	return l.Addr().String()
}

func dockerScenarios(add func(scenario)) {
	mk := func(name string, k *docker, s scenario) {
		s.name = "docker-" + name
		k.events, k.boxes = true, map[string]*box{}
		s.tasks[0].noproc = true
		prev, after := s.setup, s.after
		s.setup = func(d *driver) {
			k.d = d
			must(os.Setenv("DOCKER_HOST", "tcp://"+listen(k)))
			if prev != nil {
				prev(d)
			}
		}
		s.after = func(d *driver) {
			d.val("calls", k.taken())
			if after != nil {
				after(d)
			}
		}
		add(s)
	}
	image := func(x obj) obj { x["image"] = "example.com/img:1"; return x }
	k := &docker{}
	mk("job", k, scenario{req: "b", extra: obj{"env": []string{"S=1", "T=1"}, "volumes": []obj{{"name": "v", "hostPath": obj{"path": "/host"}}, {"name": "w", "hostPath": obj{"path": "/unused"}}}},
		tasks: []task{{n: "a", extra: image(obj{"type": "Job", "command": "run it", "args": "x y", "user": "u", "workingDir": "/w", "tty": true, "env": []string{"T=2"},
			"ports": "80:8081 90", "volumeMounts": []obj{{"name": "v", "mountPath": "/m"}}})}, {n: "b", d: "a"}},
		after: func(d *driver) {
			c := k.create
			last := map[string]string{}
			for _, e := range c.Env {
				n, v, _ := strings.Cut(e, "=")
				last[n] = v
			}
			var ports []string
			for p, b := range c.HostConfig.PortBindings {
				for _, x := range b {
					ports = append(ports, p+">"+x.HostPort)
				}
			}
			sort.Strings(ports)
			d.val("command", fmt.Sprint(c.Entrypoint, c.Cmd, c.Image))
			d.val("env", last["S"]+last["T"])
			d.val("config", fmt.Sprint(c.User, " ", c.WorkingDir, " ", c.Tty, " ", c.HostConfig.Binds, " ", ports, " ", len(c.ExposedPorts)))
			out, _ := os.ReadFile("logs/a.log")
			d.val("log", fmt.Sprint(strings.Contains(string(out), "box-out"), strings.Contains(string(out), "box-err")))
			// the same task again: the container is kept; a changed task: it is made anew
			k.events = false
			d.val("again", fmt.Sprint(d.again(), " ", k.taken()))
			d.extra["a"] = obj{"args": "z"}
			d.val("changed", fmt.Sprint(d.again(), " ", k.taken()))
		}})
	mk("fail", &docker{exit: 3}, scenario{req: "b", tasks: []task{{n: "a", extra: image(obj{"imagePullPolicy": "Never"})}, {n: "b", d: "a"}}})
	mk("service", &docker{serve: true, serves: true}, scenario{req: "a b", tasks: []task{{n: "a", svc: true, extra: image(obj{})}, {n: "b", d: "a"}},
		drive: func(d *driver) {
			d.wait("start a", 1)
			d.wait("end b", 1)
			time.Sleep(500 * time.Millisecond)
			d.stop()
		}})
	kb := &docker{}
	mk("build", kb, scenario{req: "a", tasks: []task{{n: "a", extra: obj{"image": "src"}}},
		setup: func(d *driver) {
			must(os.Mkdir("src", 0o755))
			must(os.WriteFile("src/Dockerfile", []byte("FROM scratch\n"), 0o644))
		},
		after: func(d *driver) { d.val("image", kb.create.Image) }})
}

// ---- a fake Kubernetes API server

type kube struct {
	mu    sync.Mutex
	calls []string
	objs  map[string]obj
	deny  bool
}

func (k *kube) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	k.mu.Lock()
	defer k.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	reply := func(code int, v any) { w.WriteHeader(code); _ = json.NewEncoder(w).Encode(v) }
	status := func(code int, reason string) {
		reply(code, obj{"kind": "Status", "apiVersion": "v1", "status": "Failure", "reason": reason, "code": code})
	}
	res := func(name, kind string, ns bool) obj {
		return obj{"name": name, "singularName": "", "kind": kind, "namespaced": ns, "verbs": []string{"get", "create", "delete"}}
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	switch {
	case path == "api/v1":
		reply(200, obj{"kind": "APIResourceList", "apiVersion": "v1", "groupVersion": "v1", "resources": []obj{res("namespaces", "Namespace", false), res("configmaps", "ConfigMap", true), res("services", "Service", true)}})
	case path == "apis/apps/v1":
		reply(200, obj{"kind": "APIResourceList", "apiVersion": "v1", "groupVersion": "apps/v1", "resources": []obj{res("deployments", "Deployment", true)}})
	case r.Method == "GET":
		if o := k.objs[path]; o != nil {
			reply(200, o)
			return
		}
		status(404, "NotFound")
	case r.Method == "DELETE":
		k.calls = append(k.calls, "delete:"+path)
		delete(k.objs, path)
		reply(200, obj{"kind": "Status", "apiVersion": "v1", "status": "Success"})
	case r.Method == "POST":
		if k.deny {
			status(403, "Forbidden")
			return
		}
		var o obj
		must(json.NewDecoder(r.Body).Decode(&o))
		p := fmt.Sprintf("%s/%v", path, o["metadata"].(obj)["name"])
		k.calls = append(k.calls, "create:"+p)
		k.objs[p] = o
		reply(201, o)
	default:
		status(405, "MethodNotAllowed")
	}
}

func (k *kube) taken() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := strings.NewReplacer("api/v1/", "", "apis/apps/v1/", "", "namespaces/", "").Replace(strings.Join(k.calls, " "))
	k.calls = nil
	return s
}

func dig(o any, path ...string) any {
	for _, p := range path {
		m, _ := o.(obj)
		o = m[p]
	}
	return o
}

const manifests = `apiVersion: apps/v1
kind: Deployment
metadata: {name: dep, labels: {mine: x}}
spec:
  selector: {matchLabels: {app: d}}
  template:
    metadata: {labels: {app: d}}
---
apiVersion: v1
kind: Service
metadata: {name: svc}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: cm, namespace: other}
data: {k: v1}
---
apiVersion: v1
kind: Namespace
metadata: {name: other}
`

func k8sScenarios(add func(scenario)) {
	mk := func(name string, k *kube, extra obj, broken bool, after func(d *driver)) {
		k.objs = map[string]obj{}
		extra["manifests"] = "m"
		add(scenario{name: "k8s-" + name, req: "a", nostart: true, tasks: []task{{n: "a", noproc: true, broken: broken, extra: extra}},
			setup: func(d *driver) {
				must(os.MkdirAll("m/deep", 0o755))
				must(os.WriteFile("m/deep/all.yaml", []byte(manifests), 0o644))
				must(os.WriteFile("m/readme.txt", []byte("no manifest"), 0o644))
				must(os.WriteFile("kubeconfig", []byte(fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: c
contexts: [{name: c, context: {cluster: k, user: u, namespace: ctx}}]
clusters: [{name: k, cluster: {server: "http://%s"}}]
users: [{name: u, user: {}}]
`, listen(k))), 0o644))
			}, after: after})
	}
	k := &kube{}
	mk("apply", k, obj{}, false, func(d *driver) {
		d.val("calls", k.taken())
		dep := k.objs["apis/apps/v1/namespaces/ctx/deployments/dep"]
		const l = "kit.kitproj.github.com/name"
		d.val("labels", fmt.Sprint(dig(dep, "metadata", "labels", l), dig(dep, "metadata", "labels", "mine"),
			dig(dep, "spec", "selector", "matchLabels", l), dig(dep, "spec", "selector", "matchLabels", "app"), dig(dep, "spec", "template", "metadata", "labels", l)))
		d.val("again", fmt.Sprint(d.again(), " ", k.taken()))
		must(os.WriteFile("m/deep/all.yaml", []byte(strings.Replace(manifests, "v1}", "v2}", 1)), 0o644))
		d.val("changed", fmt.Sprint(d.again(), " ", k.taken()))
	})
	k2 := &kube{}
	mk("namespace", k2, obj{"namespace": "mine"}, false, func(d *driver) { d.val("calls", k2.taken()) })
	mk("denied", &kube{deny: true}, obj{}, true, nil)
}
