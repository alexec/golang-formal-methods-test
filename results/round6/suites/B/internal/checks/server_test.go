package checks

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kitproj/kit/internal/types"
)

type nodeJSON struct {
	Name    string `json:"name"`
	Phase   string `json:"phase"`
	Message string `json:"message"`
	Task    struct {
		Sh string `json:"sh"`
	} `json:"task"`
}

type dagJSON struct {
	Nodes    map[string]nodeJSON `json:"nodes"`
	Children map[string][]string `json:"children"`
	Parents  map[string][]string `json:"parents"`
}

func (e *env) get(path string) (int, string, http.Header) {
	c := http.Client{Timeout: 10 * time.Second}
	r, err := c.Get(fmt.Sprintf("http://localhost:%d%s", e.port, path))
	if err != nil {
		return 0, err.Error(), nil
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b), r.Header
}

func (e *env) dag() (d dagJSON) {
	if code, body, _ := e.get("/dag"); code == 200 {
		if err := json.Unmarshal([]byte(body), &d); err != nil {
			e.t.Errorf("/dag is not JSON: %v", err)
		}
	}
	return d
}

func (e *env) untilPhase(task, phase string) {
	e.t.Helper()
	e.until(task+" is "+phase, func() bool { return e.dag().Nodes[task].Phase == phase })
}

// stream reads the data lines of an event stream until the check ends.
func (e *env) stream(path string) <-chan string {
	ctx, cancel := context.WithCancel(context.Background())
	e.t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://localhost:%d%s", e.port, path), nil)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	if r.StatusCode != 200 {
		e.t.Fatalf("%s: %s", path, r.Status)
	}
	c := make(chan string, 1000)
	go func() {
		defer close(c)
		defer r.Body.Close()
		s := bufio.NewScanner(r.Body)
		s.Buffer(nil, 1<<20)
		for s.Scan() {
			if d, ok := strings.CutPrefix(s.Text(), "data: "); ok {
				c <- d
			}
		}
	}()
	return c
}

func (e *env) expect(c <-chan string, what string, f func(string) bool) {
	e.t.Helper()
	after := time.After(patience)
	for {
		select {
		case s, ok := <-c:
			if !ok {
				e.t.Fatalf("stream ended before %s", what)
			}
			if f(s) {
				return
			}
		case <-after:
			e.t.Fatalf("timed out: %s", what)
		}
	}
}

func phaseIs(task, phase string) func(string) bool {
	return func(s string) bool {
		var n nodeJSON
		return json.Unmarshal([]byte(s), &n) == nil && n.Name == task && n.Phase == phase
	}
}

func TestServer(t *testing.T) {
	e := newEnv(t)
	e.port = freePort(t)
	a, b, svc, skipped, out := e.uniq("a"), e.uniq("b"), e.uniq("svc"), e.uniq("skipped"), e.uniq("out")
	bad := e.sh("exit 1")
	bad.RestartPolicy = "OnFailure"
	quiet := e.sh("while [ ! -e speak ]; do sleep 0.05; done; echo spoken; while [ ! -e go ]; do sleep 0.05; done; echo line-two")
	quiet.StalledTimeout = dur(700 * time.Millisecond)
	e.skip = []string{skipped}
	e.start(types.Tasks{
		a: quiet, b: e.sh("exit 0", a), svc: e.up(), skipped: e.sh("exit 1"), out: e.sh("exit 0"),
		e.uniq("bad"): bad,
	}, b, svc, skipped, e.uniq("bad"))
	e.until("the UI answers", func() bool { c, _, _ := e.get("/"); return c == 200 })
	if _, body, h := e.get("/"); !strings.Contains(strings.ToLower(body), "<html") || !strings.HasPrefix(h.Get("Content-Type"), "text/html") {
		t.Errorf("/ is not an HTML page: %q", h)
	}

	events := e.stream("/events")
	e.untilPhase(svc, "running")
	e.untilPhase(skipped, "skipped")
	e.untilPhase(e.uniq("bad"), "failed")
	e.untilPhase(a, "stalled")
	d := e.dag()
	if d.Nodes[b].Phase != "pending" {
		t.Errorf("blocked task is %q, want pending", d.Nodes[b].Phase)
	}
	if _, ok := d.Nodes[out]; ok || len(d.Nodes) != 5 {
		t.Errorf("/dag has the wrong nodes: %v", d.Nodes)
	}
	if fmt.Sprint(d.Children[a]) != "["+b+"]" || fmt.Sprint(d.Parents[b]) != "["+a+"]" {
		t.Errorf("/dag has the wrong edges: %v %v", d.Children, d.Parents)
	}
	if d.Nodes[a].Name != a || d.Nodes[a].Task.Sh == "" {
		t.Errorf("/dag node lacks fields: %+v", d.Nodes[a])
	}
	e.expect(events, "stalled event", phaseIs(a, "stalled"))

	// a late client gets the current state
	late := e.stream("/events")
	seen := map[string]bool{}
	e.expect(late, "a state for each node", func(s string) bool {
		var n nodeJSON
		if err := json.Unmarshal([]byte(s), &n); err != nil {
			t.Errorf("event is not JSON: %q", s)
		}
		seen[n.Name] = true
		return len(seen) == 5
	})

	e.write("speak", "")
	e.expect(events, "running event after output", phaseIs(a, "running"))
	logs := e.stream("/logs/" + a)
	e.expect(logs, "logged line", func(s string) bool { return s == "spoken" })
	e.write("go", "")
	e.expect(logs, "line logged later", func(s string) bool { return s == "line-two" })
	e.expect(events, "succeeded event", phaseIs(a, "succeeded"))
	e.untilPhase(b, "succeeded")
	if c, _, _ := e.get("/logs/no-such-task"); c != 404 {
		t.Errorf("logs of an unknown task: status %d, want 404", c)
	}

	e.cancel() // open streams must not delay the exit
	_ = e.wait()
	e.until("the UI stops", func() bool { c, _, _ := e.get("/"); return c == 0 })
}

// A service that is stalled while it starts goes back to starting, and is
// not ready.
func TestStalledWhileStarting(t *testing.T) {
	e := newEnv(t)
	e.port = freePort(t)
	svc, child := e.uniq("svc"), e.uniq("child")
	x := e.sh("while [ ! -e speak ]; do sleep 0.05; done; echo hello; exec sleep 300")
	x.Ports = types.Ports{{ContainerPort: uint16(freePort(t))}}
	x.StalledTimeout = dur(6 * time.Second)
	e.start(types.Tasks{svc: x, child: e.sh("echo child >> trace", svc)}, child)
	e.untilPhase(svc, "stalled")
	e.write("speak", "")
	e.untilPhase(svc, "starting")
	e.wantCount("child", 0)
}
